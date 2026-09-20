package main

import "fmt"

// KDJSMA 的 K/D 递推权重。
//
// 0.666 + 0.334 在 float64 下正好等于 1.0，所以这其实就是经典的 K = (2*K[1] + RSV)/3、
// D = (2*D[1] + K)/3 —— 也就是"K/D 各自做一次 3 周期平滑"，只不过原脚本把权重写死
// 成小数。写成常量而不是每次调用算 2/3、1/3，是为了让取值与原脚本逐位一致。
const (
	kdjsmaWeightPrev = 0.666
	kdjsmaWeightCurr = 0.334
)

// KDJSMAValue 是一根 K 线的 KDJSMA 取值。
//
// 按值返回，理由同 KDJValue：指针版本每次调用都要堆分配一个对象并装箱。
//
// 三条线都是"平滑之后"的输出（原脚本的 plot 也只有这三条）：K / D 是递推量各自再过
// 一次 SMA，J 是 3K-2D 再过一次 SMA。未平滑的原始 K / D 只在本指标内部使用。
type KDJSMAValue struct {
	K float64 // K 的 kSmooth 根 SMA
	D float64 // D 的 dSmooth 根 SMA
	J float64 // 3K-2D 的 jSmooth 根 SMA（3K-2D 里的 K/D 是未平滑的）
}

func (v KDJSMAValue) String() string {
	return fmt.Sprintf("K: %.4f, D: %.4f, J: %.4f", v.K, v.D, v.J)
}

// kdjsmaParam 是一个具体 (RSV 周期, K 平滑, D 平滑, J 平滑) 组合的 KDJSMA 运行状态。
//
// 状态是常数大小，与 K 线根数无关（默认参数 14/3/3/3 时约 460 B）：
//
//	highs/lows   2 × rangeLen × 8 B  ← RSV 的极值窗口，14 时 224 B
//	k/d/jRing    3 × n × 8 B         ← 三条输出线的 SMA 窗口，3 时 72 B
//	其余         ~160 B（含三个窗口的滚动和）
//
// 递推式（照抄 Pine 脚本，只不过把逐根赋值写成了向前的递推）：
//
//	RSV = ta.stoch(close, high, low, rangeLen)
//	K   = 0.666 * nz(K[1], 50) + 0.334 * nz(RSV, 50)
//	D   = 0.666 * nz(D[1], 50) + 0.334 * nz(K, 50)
//	J   = sma(3*K - 2*D, jSmooth)      ← 这里的 K/D 是未平滑的那两个
//	K_s = sma(K, kSmooth)
//	D_s = sma(D, dSmooth)
//
// 它是一个变种，和本包已有的 KDJ 有三处刻意的差别：
//
//  1. K/D 的递推权重写死 0.666/0.334（等价于 3 周期平滑），不再由 k/d 参数控制；
//     可调的是三条输出线各自的 SMA 长度。
//  2. RSV 取不到时按 50 处理（Pine 的 nz(RSV, 50)）：极值窗口没攒满时是 50，
//     最高价等于最低价（Pine 里 ta.stoch 得 na）时也是 50。KDJ 那两处都记 0。
//     于是暖机期 K/D 恒等于 50，从 50 这条中线出发，而不是从 0 出发。
//  3. J 不再直接输出 3K-2D，而是对它再做一次 SMA；K、D 也各做一次 SMA。
//
// 三条输出线的平滑是"窗口量"：各自维护一个 n 槽环形窗口 + 一个滚动和，求和进出相抵，
// 每根 O(1)、零分配，与周期无关（代价是滚动和的浮点累积误差，同 SMA）。
//
// 滑窗透明：全局序号只增不减，已经算过的根永远不需要重算；窗口左移既不改已经返回
// 过的数值，也不需要搬运历史。
type kdjsmaParam struct {
	rangeLen, kLen, dLen, jLen int

	// highs/lows 是 RSV 的极值窗口，槽位按全局序号取模定位（同 KDJ）：
	// 窗口内任意两根的序号差 < max，因此同一时刻不会冲突。
	highs  []float64
	lows   []float64
	filled int // 已经写入多少根（上限 rangeLen）

	// prevK / prevD 是 K/D 递推的上一步；初值 50，对应 Pine 的 nz(K[1], 50)。
	prevK, prevD float64

	// kRing/dRing/jRing 是三条输出线的 SMA 窗口，槽位同样按全局序号取模定位（同上面的
	// RSV 极值窗口）；kSum/dSum/jSum 是各自窗口内的滚动和，进一根、出第 g-n 根，每根
	// O(1)，与周期无关。
	kRing, dRing, jRing []float64
	kSum, dSum, jSum    float64

	// 三个窗口同进同出 —— 每次 reset / rewarm 都一起清空，每根也一起推进 —— 所以
	// "攒了多少根"用一个计数器就够：smoothFilled >= 某条的周期时，那条才算攒满。
	// 它的上限取三条里最长的周期（maxLen），否则最长的 J 线永远等不到"满"。
	smoothFilled, maxLen int

	val KDJSMAValue
	ck  int64 // 已计算到的全局序号；-1 表示未计算
}

func newKDJSMAParam(rangeLen, kLen, dLen, jLen int) *kdjsmaParam {
	return &kdjsmaParam{
		rangeLen: rangeLen,
		kLen:     kLen,
		dLen:     dLen,
		jLen:     jLen,
		highs:    make([]float64, rangeLen),
		lows:     make([]float64, rangeLen),
		prevK:    50, // nz(K[1], 50)：第一根的 K[1] 是 na，取 50
		prevD:    50,
		kRing:    make([]float64, kLen),
		dRing:    make([]float64, dLen),
		jRing:    make([]float64, jLen),
		maxLen:   max(kLen, dLen, jLen),
		ck:       -1,
	}
}

func (p *kdjsmaParam) reset() {
	p.filled = 0
	clear(p.highs)
	clear(p.lows)
	p.prevK, p.prevD = 50, 50
	p.resetSmooth()
	p.val = KDJSMAValue{}
	p.ck = -1
}

// rsv 返回全局序号 g 这一根的 RSV，取不到时按 50（Pine 的 nz(RSV, 50)）。
//
// 每根扫一次 rangeLen 个槽求极值（极值不可减，只能扫，这点和 KDJ 一样）。
func (p *kdjsmaParam) rsv(t *Ta, g int64) float64 {
	k := &t.bars[t.slot(g)]
	slot := int(g % int64(p.rangeLen))
	p.highs[slot] = k.High
	p.lows[slot] = k.Low
	if p.filled < p.rangeLen {
		p.filled++
	}
	if p.filled < p.rangeLen {
		return 50
	}

	hi, lo := p.highs[0], p.lows[0]
	for i := 1; i < p.rangeLen; i++ {
		if p.highs[i] > hi {
			hi = p.highs[i]
		}
		if p.lows[i] < lo {
			lo = p.lows[i]
		}
	}
	if hi <= lo {
		return 50 // 全平盘：Pine 的 ta.stoch 在这里是 na，nz 之后同样是 50
	}
	return (k.Close - lo) / (hi - lo) * 100
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 前提：p.ck <= g，且三条平滑的窗口要么是连续的，要么刚被清空过。advance 会在断档
// 时先 rewarm，来保证这一点。
func (p *kdjsmaParam) bar(t *Ta, g int64) {
	rsv := p.rsv(t, g)

	kk := kdjsmaWeightPrev*p.prevK + kdjsmaWeightCurr*rsv
	dd := kdjsmaWeightPrev*p.prevD + kdjsmaWeightCurr*kk
	p.prevK, p.prevD = kk, dd

	// 三条线各推一次窗口（进这一根、出第 g-周期 那根）；没攒满的那条记 0（与 ta.SMA
	// 未满窗记 0 一致），显式写 0 而不是留着上一次的值，是为了断档重来之后不残留旧值。
	p.val = KDJSMAValue{}

	// 先记账再比较：本根已经写进窗口，所以"攒满"的判定要把本根算进去 —— 第 kLen 根
	// 推进来的时候就要出第一个 K，而不是再等一根。
	if p.smoothFilled < p.maxLen {
		p.smoothFilled++
	}

	slot := int(g % int64(p.kLen))
	p.kSum += kk - p.kRing[slot]
	p.kRing[slot] = kk
	if p.smoothFilled >= p.kLen {
		p.val.K = p.kSum / float64(p.kLen)
	}

	slot = int(g % int64(p.dLen))
	p.dSum += dd - p.dRing[slot]
	p.dRing[slot] = dd
	if p.smoothFilled >= p.dLen {
		p.val.D = p.dSum / float64(p.dLen)
	}

	slot = int(g % int64(p.jLen))
	jj := 3*kk - 2*dd
	p.jSum += jj - p.jRing[slot]
	p.jRing[slot] = jj
	if p.smoothFilled >= p.jLen {
		p.val.J = p.jSum / float64(p.jLen)
	}

	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)。断档（被冷落超过 max 根）时的处理按"量的性质"
// 分开，这一点和 SMA 一致、和 ATR/RSI/OBV 不同：
//
//   - 递推量（K、D 的上一步）接着走：它们由上一根推出来，跳过的根只影响一次增量；
//   - 窗口量（RSV 的极值窗口、三条输出线的滚动和）全部清掉重来：它们只取决于最近
//     若干根，断档后 ring 里留的是"别的根"的值，继续按 g%n 去减/去扫就会算错。
//
// 重来的语义是确定的：极值窗口与三条平滑线都从窗口最早一根重新累积，而 K/D 的递推值
// 接着走。所以断档之后的结果既不是"假装没断过"，也不等于在同一份数据上冷启动
// （冷启动的 K/D 从 50 出发）—— 它是"递推状态照旧、窗口重新暖机"。
func (p *kdjsmaParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	if p.ck >= 0 && start > p.ck+1 {
		p.rewarm()
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// rewarm 断档后清掉所有窗口量，保留 K/D 的递推状态。
func (p *kdjsmaParam) rewarm() {
	p.filled = 0
	clear(p.highs)
	clear(p.lows)
	p.resetSmooth()
	p.val = KDJSMAValue{}
}

// resetSmooth 清空三条输出线的窗口（reset 与 rewarm 共用）。
//
// 与 smaParam.reset 同理：滚动和的正确性依赖"还没写过的槽是 0"。
func (p *kdjsmaParam) resetSmooth() {
	clear(p.kRing)
	clear(p.dRing)
	clear(p.jRing)
	p.kSum, p.dSum, p.jSum = 0, 0, 0
	p.smoothFilled = 0
}

// KDJSMA 返回最新一根 K 线的平滑随机指标。
//
// 命名遵循"主名称在前、变种在后"：KDJ 是本体，SMA 是它在 KDJ 之上多做的那一道处理 ——
// K、D、J 三条输出线各做一次 SMA 平滑（长度由后三个参数分别指定），而 K/D 的递推权重
// 固定为 0.666/0.334（等价于经典的 3 周期平滑）。曲线更平滑、假信号更少，代价是拐点
// 更滞后。
//
// 典型用法是原脚本的默认参数 ta.KDJSMA(14, 3, 3, 3)：RSV 周期 14，K/D/J 各 3 周期
// SMA。四个参数都必须 >= 1。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，只对
// 新增的根做一次 O(rangeLen) 的极值扫描加常数次平滑，全程零分配。
//
// 暖机期：RSV 取不到时按 50 计（见 kdjsmaParam 的说明），三条输出线在各自的 SMA 窗口
// 攒满之前记 0（与 ta.SMA 一致）。要判断有效性，看窗口长度是否 >= max(RSV 周期,
// kSmooth, dSmooth, jSmooth)。
func (t *Ta) KDJSMA(rangeLen, kSmooth, dSmooth, jSmooth int) (KDJSMAValue, error) {
	if rangeLen < 1 || kSmooth < 1 || dSmooth < 1 || jSmooth < 1 {
		return KDJSMAValue{}, errBadParams
	}
	if t.count == 0 {
		return KDJSMAValue{}, errNoData
	}

	p := t.kdjsmaParam(rangeLen, kSmooth, dSmooth, jSmooth)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// kdjsmaParam 取出（或惰性创建）某个参数组合的状态。
//
// 组合数通常只有个位数，线性扫描几个 int 比较比查 map 快，也省掉了一处 GC 根，
// 和 KDJ/MACD 的做法一致。
func (t *Ta) kdjsmaParam(rangeLen, kSmooth, dSmooth, jSmooth int) *kdjsmaParam {
	for _, p := range t.kdjsmaParams {
		if p.rangeLen == rangeLen && p.kLen == kSmooth && p.dLen == dSmooth && p.jLen == jSmooth {
			return p
		}
	}
	p := newKDJSMAParam(rangeLen, kSmooth, dSmooth, jSmooth)
	t.kdjsmaParams = append(t.kdjsmaParams, p)
	return p
}
