package main

import "fmt"

// MACDDEMAValue 是一根 K 线的 MACDDEMA 取值。
//
// 按值返回，理由同 MACDValue：指针版本每次调用都要堆分配一个对象并装箱进 interface{}。
//
// 三个字段与 MACDValue 一一对应，方便同参数下与标准 MACD 并排比对：MACDDEMA 的三条线
// 都比 MACD 更贴价、转向更早（滞后约减半）。
type MACDDEMAValue struct {
	MACD   float64 // DEMA(fast) - DEMA(slow)
	Signal float64 // MACD 线的 signal 周期 DEMA
	Hist   float64 // MACD - Signal，即柱：> 0 对应原脚本的绿柱，< 0 是红柱
}

func (v MACDDEMAValue) String() string {
	return fmt.Sprintf("macd: %.4f, signal: %.4f, hist: %.4f", v.MACD, v.Signal, v.Hist)
}

// demaLeg 是 MACDDEMA 里的一条 DEMA 腿，也就是一个周期的"快线"：
//
//	first  = EMA(price, n)
//	second = EMA(first, n)
//	val    = 2*first - second
//
// 第一级就是普通的 EMA(price, n)，与 Ta.EMA(n, src) 是同一条平滑，所以 shared 直接
// 指向 t.emaParams 里那个实例（和 macd.go 复用快慢线 EMA 是同一套做法）：Ta.EMA
// 读到的就是同一份结果，同一条平滑不跑第二遍、不另占内存。
//
// 第二级收的是第一级的输出、不是 K 线，没有第二个使用者，永远是本腿私有；它只需要
// alpha，n / src 用不上。
//
// 整条腿的状态是常数大小（local + second 两个 emaParam，约 250 B），与 K 线根数无关。
//
// local / ref 的用途与 macdParam 的 localFast / fastRef 完全一致：共享状态只能往前推、
// 不能回退，需要重放而它已经跑过头时就换成私有副本，见 macddemaParam.advance。
type demaLeg struct {
	n int // 两级的周期（相同），reset 时换算成 alpha

	shared *emaParam // Ta.emaCalc 返回的共享实例，first 的权威状态
	local  emaParam  // 共享状态跑过头之后的私有副本（配置从 shared 拷来）
	ref    *emaParam // 当前实际在用的第一级：shared 或 &local

	second emaParam // second = EMA(first, n)

	val float64 // 本腿的 DEMA 值
}

// reset 把本腿恢复到刚创建时的状态，并让第一级重新指向共享实例。
//
// local 用赋值从共享实例拷贝，是为了连 n / alpha / src 这些配置一起带过来（reset 只清
// 数值，不动配置）。共享的 EMA 由 Ta.ResetIndicators 里 emaParams 那一轮统一清零，这里
// 不去动它。
func (l *demaLeg) reset() {
	l.local = *l.shared
	l.local.reset()
	l.second = emaParam{alpha: 2.0 / float64(l.n+1), ck: -1}
	l.ref = l.shared
	l.val = 0
}

// align 把第一级补齐到 start-1，返回能否继续用共享状态。
//
// 返回 false 表示状态已经跑到 start 之后：EMA 推过一根就取不回"那根之前"的值，也就
// 没办法重放，调用方只能改用本地状态。
//
// 边界：ref.ck == start 仍然可用 —— 那一根的 EMA 值已经在 ref.val 里（同周期同源的
// Ta.EMA 刚在本根推过它），advance 到 start-1 是空操作，bar 里的 `ck < g` 判断也不会
// 再推第二次。所以只有真缺了不止一根（ref.ck > start）才回退。判断与 macdParam.align
// 保持一致。
func (l *demaLeg) align(t *Ta, start int64) bool {
	if l.ref.ck > start {
		return false
	}
	if l.ref.ck < start-1 {
		l.ref.advance(t, start-1)
	}
	return true
}

// fallback 把第一级换成私有副本：配置与共享实例相同、数值清零，之后两条腿完全自给自足，
// 与共享状态再无交集。
func (l *demaLeg) fallback() {
	l.local = *l.shared
	l.local.reset()
	l.second.reset()
	l.ref = &l.local
}

// bar 用第 g 根的价格把本腿推进到 g。
//
// ref.ck == g 时第一级跳过推进、直接取 ref.val（那是别人在本根推出来的、同一个值）；
// 第二级必须每根都推一次，所以不放在这个判断里。
func (l *demaLeg) bar(price float64, g int64) {
	if l.ref.ck < g {
		l.ref.next(price, g)
	}
	l.second.next(l.ref.val, g)
	l.val = 2*l.ref.val - l.second.val
}

// macddemaParam 是一个具体 (fast, slow, signal, src) 组合的 MACDDEMA 运行状态。
//
// 它就是标准 MACD（见 macd.go）把三条 EMA 递推各自换成一次 DEMA：
//
//	fast  = 2*EMA(close, fast) - EMA(EMA(close, fast), fast)   ← 对收盘价
//	slow  = 2*EMA(close, slow) - EMA(EMA(close, slow), slow)   ← 对收盘价
//	macd  = fast - slow
//	sig   = 2*EMA(macd, signal) - EMA(EMA(macd, signal), signal) ← 源是 MACD 线
//	hist  = macd - sig
//
// 与 MACD 的差别也仅此一处：滤波器的阶数从 1 级变 2 级，参数含义、复用方式、滑窗语义
// （全局序号只增不减、已经算过的根不重算）全部不变。DEMA 的滞后约为同周期 EMA 的一半，
// 代价是对噪声更敏感、暖机更慢。
//
// 状态是常数大小（两条腿各约 250 B，信号线两级约 100 B），与 K 线根数无关。
type macddemaParam struct {
	fast, slow, signal int
	src                string
	signalAlpha        float64

	fastLeg, slowLeg demaLeg

	// 信号线的两级：EMA(macd) 与 EMA(EMA(macd))。源是 MACD 线，不在 K 线上，也就没有
	// 别人可以复用（同 macdParam.signalSt），只需要 alpha。
	signalA emaParam
	signalB emaParam

	ck   int64 // 已计算到的全局序号；-1 表示未计算
	last MACDDEMAValue
}

// reset 把本组合恢复到刚创建时的状态，并让两条腿重新指向共享实例。
func (p *macddemaParam) reset() {
	p.fastLeg.reset()
	p.slowLeg.reset()
	p.signalA = emaParam{alpha: p.signalAlpha, ck: -1}
	p.signalB = emaParam{alpha: p.signalAlpha, ck: -1}
	p.ck = -1
	p.last = MACDDEMAValue{}
}

// align 把两条腿的第一级都补齐到 start-1，返回能否继续用共享状态。
//
// 两条腿必须一起判定：MACD 线是两者相减，只有都取到同一根的值才有意义。任何一条腿的
// 共享状态跑过头，就整体回退（先推进过的那条腿多走一步无害：advance 是幂等的单调推进，
// 数值不会因此改变，Ta.EMA 读到的仍是同一份结果）。
func (p *macddemaParam) align(t *Ta, start int64) bool {
	if p.fastLeg.ref.ck > start || p.slowLeg.ref.ck > start {
		return false
	}
	if p.fastLeg.ref.ck < start-1 {
		p.fastLeg.ref.advance(t, start-1)
	}
	if p.slowLeg.ref.ck < start-1 {
		p.slowLeg.ref.advance(t, start-1)
	}
	return true
}

// fallback 丢掉共享状态，两条腿换成私有副本并"从窗口最早一根重新暖机"。
func (p *macddemaParam) fallback() {
	p.fastLeg.fallback()
	p.slowLeg.fallback()
	p.signalA.reset()
	p.signalB.reset()
}

// bar 用已经推进到本根的腿，算出这一根的 MACDDEMA 三条件。
func (p *macddemaParam) bar(price float64, g int64) {
	p.fastLeg.bar(price, g)
	p.slowLeg.bar(price, g)

	macd := p.fastLeg.val - p.slowLeg.val
	p.signalA.next(macd, g)
	p.signalB.next(p.signalA.val, g)
	sig := 2*p.signalA.val - p.signalB.val

	p.last = MACDDEMAValue{MACD: macd, Signal: sig, Hist: macd - sig}
}

// advance 把状态推进到全局序号 upto（含）。
//
// 与 macdParam.advance 同形：逐根驱动，每根先把复用到的一级 EMA 状态推到这根，再走自己
// 的常数次运算，所以既不会重复算 EMA，也不会为 EMA 存历史。
func (p *macddemaParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}

	// 共享的 EMA 只能往前推、不能回退。需要重放而它已经跑过头时，改用本地状态，并把整条
	// 链在可见窗口上重算一遍：这样"回退"有确定的含义 —— 相当于这个组合刚被创建、窗口里
	// 能看见多少历史就用多少（同 macdParam.advance）。
	//
	// 不这么做而是硬接着共享状态往下算的话，第一级的暖机锚点会被悄悄挪到别处，从而改掉
	// 已经返回过的数值。本地状态是私有的，共享状态原地不动，仍然由 Ta.EMA 驱动。
	if !p.align(t, start) {
		p.fallback()
		start = t.base
	}

	for g := start; g <= upto; g++ {
		p.bar(t.bars[t.slot(g)].price(p.src), g)
	}
	p.ck = upto
}

// MACDDEMA 返回最新一根 K 线的 DEMA-MACD 线、信号线与柱。
//
// 命名遵循"主名称在前、变种在后"：MACD 是本体，DEMA 是它换用的平滑方式 —— 把 MACD 的
// 三条 EMA 递推全部换成 DEMA（双重 EMA），社区也称之为 "DEMA MACD"。原脚本叫它 Zero Lag，
// 但 DEMA 只是把滞后压到同周期 EMA 的一半左右、并没有真的消除滞后，所以这里按滤波器的
// 实际身份命名。调用方式与 MACD 完全一致：ta.MACDDEMA(12, 26, 9)。
//
// 默认使用 SrcClose；要指定其他源传第四个参数，例如：
//
//	m, _ := ta.MACDDEMA(12, 26, 9)            // 收盘价
//	m, _ := ta.MACDDEMA(12, 26, 9, SrcHigh)   // 最高价
//
// 首次调用会把窗口内所有历史一次补齐；之后重复调用从上次算到的全局序号继续，全程零分配。
//
// 三条线从第一根起就有值（EMA 首值取源值），所以头几十根处于暖机期、数值没有参考意义。
// 暖机期比 MACD 更长：两级串联的 EMA 都要收敛，建议至少等 3 倍 slow 根以后再参考。
//
// 复用：两级里的第一级直接就是 EMA(fast, src) / EMA(slow, src) 的状态，与 Ta.EMA 共享，
// 同一条平滑不会算两遍；两个 API 的调用顺序没有要求（见 advance 里本地状态回退的说明）。
func (t *Ta) MACDDEMA(fast, slow, signal int, src ...string) (MACDDEMAValue, error) {
	if fast < 1 || slow < 1 || signal < 1 {
		return MACDDEMAValue{}, errBadParams
	}
	if t.count == 0 {
		return MACDDEMAValue{}, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.macddemaParamCalc(fast, slow, signal, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.last, nil
}

// macddemaParamCalc 取出（或惰性创建）某个参数组合的状态。
func (t *Ta) macddemaParamCalc(fast, slow, signal int, src string) *macddemaParam {
	for _, p := range t.macddemaParams {
		if p.fast == fast && p.slow == slow && p.signal == signal && p.src == src {
			return p
		}
	}
	p := &macddemaParam{
		fast:        fast,
		slow:        slow,
		signal:      signal,
		src:         src,
		signalAlpha: 2.0 / float64(signal+1),
		// 两条腿的第一级复用同 (周期, 价格源) 的 EMA 状态；fast == slow 时拿到的是同一个
		// 实例，此时 macd 恒为 0，递推照样成立。
		fastLeg: demaLeg{n: fast, shared: t.emaCalc(fast, src)},
		slowLeg: demaLeg{n: slow, shared: t.emaCalc(slow, src)},
	}
	p.reset() // 初值只在一处定义，Ta.ResetIndicators 走的也是这一份
	t.macddemaParams = append(t.macddemaParams, p)
	return p
}
