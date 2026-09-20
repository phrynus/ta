package main

import "fmt"

// MACDValue 是一根 K 线的 MACD 取值。
//
// 按值返回，理由同 KDJValue / SuperTrendValue：指针版本每次调用都要堆分配一个
// 对象并装箱进 interface{}。
type MACDValue struct {
	MACD   float64 // 快线 EMA - 慢线 EMA
	Signal float64 // MACD 线的 signal 周期 EMA
	Hist   float64 // MACD - Signal，即柱
}

func (v MACDValue) String() string {
	return fmt.Sprintf("macd: %.4f, signal: %.4f, hist: %.4f", v.MACD, v.Signal, v.Hist)
}

// macdParam 是一个具体 (fast, slow, signal, src) 组合的 MACD 运行状态。
//
// MACD 本质是三条串起来的 EMA 递推，状态是常数大小（200 B），与 K 线根数
// 无关：
//
//	macd   = EMA(fast, src) - EMA(slow, src)
//	signal = EMA(macd, signal)     ← 源是 MACD 线，不是价格
//	hist   = macd - signal
//
// 和 EMA/ATR 一样，滑窗对它透明：全局序号只增不减，已经算过的根不重算。
//
// 复用：快线与慢线就是别人也可能要的 EMA(fast, src) / EMA(slow, src)，所以
// sharedFast/sharedSlow 直接指向 t.emaParams 里那两个实例，平时驱动的就是它们，
// Ta.EMA(fast) 读到的就是同一份结果 —— 同一段平滑不跑第二遍、不另占内存
// （和 supertrend 复用 ATR 是同一套做法）。
//
// 信号线的源是 MACD 线，没有第二个使用者，也没有价格源可以去复用，所以永远是
// 本组合私有的；它只需要 alpha，n / src 用不上。
//
// fastRef/slowRef 指向"当前实际在用"的那一份：正常时是共享的，只有在共享状态
// 已经跑到需要重放的位置之后时，才换成 localFast/localSlow（见 advance）。
type macdParam struct {
	fast, slow, signal int
	src                string
	signalAlpha        float64

	sharedFast, sharedSlow *emaParam
	fastRef, slowRef       *emaParam
	localFast, localSlow   emaParam
	signalSt               emaParam

	ck   int64 // 已计算到的全局序号；-1 表示未计算
	last MACDValue
}

// reset 把本组合恢复到刚创建时的状态，并让快慢线重新指向共享实例。
//
// localFast/localSlow 用赋值从共享实例拷贝，是为了连 n / alpha / src 这些配置
// 一起带过来（reset 只清数值，不动配置）。共享的 EMA 由 Ta.Reset 里 emaParams
// 那一轮统一清零，这里不去动它。
func (p *macdParam) reset() {
	p.localFast = *p.sharedFast
	p.localFast.reset()
	p.localSlow = *p.sharedSlow
	p.localSlow.reset()
	p.signalSt = emaParam{alpha: p.signalAlpha, ck: -1}
	p.fastRef, p.slowRef = p.sharedFast, p.sharedSlow
	p.ck = -1
	p.last = MACDValue{}
}

// align 把快慢线状态补齐到 start-1，返回能否继续用它们。
//
// 返回 false 表示状态已经跑到 start 之后：EMA 推过一根就取不回"那根之前"的
// 值，也就没办法重放，调用方只能改用本地状态。
//
// 边界：ref.ck == start 仍然可用 —— 那一根的 EMA 值已经在 ref.val 里（同周期同源的
// Ta.EMA 刚在本根推过它），advance 到 start-1 是空操作，bar 里的 `ck < g` 判断也不会
// 再推第二次。所以只有真缺了不止一根（ref.ck > start）才回退，MACDDEMA 用的是同一个
// 判据（见 demaLeg.align）。
func (p *macdParam) align(t *Ta, start int64) bool {
	if p.fastRef.ck > start || p.slowRef.ck > start {
		return false
	}
	if p.fastRef.ck < start-1 {
		p.fastRef.advance(t, start-1)
	}
	if p.slowRef.ck < start-1 {
		p.slowRef.advance(t, start-1)
	}
	return true
}

// bar 用已经推进到本根的快慢线，算出这一根的 MACD / 信号 / 柱。
func (p *macdParam) bar(g int64) {
	macd := p.fastRef.val - p.slowRef.val
	p.signalSt.next(macd, g)
	p.last = MACDValue{MACD: macd, Signal: p.signalSt.val, Hist: macd - p.signalSt.val}
}

// advance 把状态推进到全局序号 upto（含）。
//
// 快慢线是逐根驱动的：每根先把复用到的 EMA 状态推到这根，再走自己的常数次运算，
// 所以既不会重复算 EMA，也不会为 EMA 存历史。
func (p *macdParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}

	// 共享的 EMA 只能往前推、不能回退。需要重放而它已经跑过头时，改用本地状态，
	// 并把整条链在可见窗口上重算一遍：这样"回退"有确定的含义 —— 相当于这个组合
	// 刚被创建、窗口里能看见多少历史就用多少。
	//
	// 不这么做而是硬接着共享状态往下算的话，快慢线的暖机锚点会被悄悄挪到别处，
	// 从而改掉已经返回过的数值（同周期同源的实测偏差可以参考 supertrend 那边
	// ATR 的 0.5%）。本地状态是私有的，共享状态原地不动，仍然由 Ta.EMA 驱动。
	//
	// 触发条件不常见（同周期同源 + 共享状态比本组合领先一根以上，比如中段被冷落了很久
	// 而 Ta.EMA 一直在被调用），并且只发生一次：
	// 之后这个组合一直用本地状态，与共享状态再无交集。
	if !p.align(t, start) {
		p.localFast = *p.sharedFast
		p.localFast.reset()
		p.localSlow = *p.sharedSlow
		p.localSlow.reset()
		p.signalSt.reset()
		p.fastRef, p.slowRef = &p.localFast, &p.localSlow
		start = t.base
	}

	for g := start; g <= upto; g++ {
		price := t.bars[t.slot(g)].price(p.src)
		if p.fastRef.ck < g {
			p.fastRef.next(price, g)
		}
		if p.slowRef.ck < g {
			p.slowRef.next(price, g)
		}
		p.bar(g)
	}
	p.ck = upto
}

// MACD 返回最新一根 K 线的 MACD 线、信号线与柱。
//
// 对应 Pine 的 ta.macd(source, fastlen, slowlen, signalLen)：ta.MACD(12, 26, 9)。
// 默认使用 SrcClose；要指定其他源传第四个参数，例如：
//
//	macd, _ := ta.MACD(12, 26, 9)            // 收盘价
//	macd, _ := ta.MACD(12, 26, 9, SrcHigh)   // 最高价
//
// 首次调用会把窗口内所有历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。
//
// 三条线从第一根起就有值（Pine 的 ta.ema 也是拿源值当第一个值），所以头几十根
// 处于暖机期、数值没有参考意义，至少要等 slow + signal 根以后再用。
//
// 复用：快慢线直接用 EMA(fast, src) / EMA(slow, src) 的状态，与 Ta.EMA 共享，
// 同一条平滑不会算两遍；两个 API 的调用顺序没有要求（见 advance 里本地状态回退
// 的说明）。
func (t *Ta) MACD(fast, slow, signal int, src ...string) (MACDValue, error) {
	if fast < 1 || slow < 1 || signal < 1 {
		return MACDValue{}, errBadParams
	}
	if t.count == 0 {
		return MACDValue{}, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.macdParam(fast, slow, signal, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.last, nil
}

// macdParam 取出（或惰性创建）某个参数组合的状态。
func (t *Ta) macdParam(fast, slow, signal int, src string) *macdParam {
	for _, p := range t.macdParams {
		if p.fast == fast && p.slow == slow && p.signal == signal && p.src == src {
			return p
		}
	}
	p := &macdParam{
		fast:        fast,
		slow:        slow,
		signal:      signal,
		src:         src,
		signalAlpha: 2.0 / float64(signal+1),
		// 快慢线复用同 (周期, 价格源) 的 EMA 状态；fast == slow 时拿到的是同一个
		// 实例，此时 macd 恒为 0，递推照样成立。
		sharedFast: t.emaCalc(fast, src),
		sharedSlow: t.emaCalc(slow, src),
	}
	p.reset() // 初值只在一处定义，Ta.Reset 走的也是这一份
	t.macdParams = append(t.macdParams, p)
	return p
}
