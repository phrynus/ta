package main

// rmaParam 是一个具体 (周期, 价格源) 组合的 RMA / SMMA 运行状态。
//
// RMA（Rolling Moving Average）就是 Wilder 平滑，等价于 alpha = 1/n 的 EMA；
// 本包里 SMMA 是它的别名（cinar 的 Rma 与 Smma 也是同公式同初值，只有默认
// 周期不同：20 vs 7）。状态是常数大小（约 64 B），与 K 线根数无关。
//
// 递推式：
//
//	RMA_0 = mean(src_1..src_n)                      ← 初值：前 n 根的简单平均
//	RMA_i = ((n-1) * RMA_{i-1} + src_i) / n
//
// 与 emaParam 的差别只在初值和 alpha：
//
//	EMA：初值 = 第一个源值，alpha = 2/(n+1)   ← Pine 的 ta.ema / cinar 的 Ema 用 SMA 起头
//	RMA：初值 = 前 n 根的 SMA，alpha = 1/n    ← TA-Lib / Pine 的 ta.rma / cinar 的 Rma
//
// ATR 与 RSI 内部各自做了同样的事（前 n 个取平均再递推），但它们的源不是
// 价格（TR、涨跌幅），所以没有复用这里的状态；而 RMA 作用在任意价格源上，
// 需要一份独立的、按 (周期, 源) 定位的状态。
//
// 滑窗对它透明：全局序号只增不减，已经算过的根永远不需要重算。
type rmaParam struct {
	n   int
	src string

	val  float64 // 当前 RMA
	sum  float64 // 初值阶段的源值累加
	seen int     // 初值阶段已经累加的根数
	init bool    // val 是否已经有效
	ck   int64   // 已计算到的全局序号；-1 表示还没算过
}

func (p *rmaParam) reset() {
	p.val = 0
	p.sum = 0
	p.seen = 0
	p.init = false
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 每根的成本是 1 次乘加 + 1 次除法，零分配、无切片、无 map。
func (p *rmaParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].price(p.src)

	if p.init {
		p.val = (float64(p.n-1)*p.val + v) / float64(p.n)
	} else {
		// 初值阶段：先攒够 n 根，取简单平均作为起点。
		p.sum += v
		p.seen++
		if p.seen >= p.n {
			p.val = p.sum / float64(p.seen)
			p.init = true
		}
	}
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)：正常增量场景只算新来的那 1 根；
// 窗口已经滑过了未计算的区间时就从窗口最早的一根开始补，已累积的值不重置
// （RMA 是递推量，跳过的根只影响一次增量，和 ATR / RSI / OBV 同类）。
func (p *rmaParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// RMA 返回最新一根 K 线的 Wilder 平滑均值。
//
// 对应 Pine 的 ta.rma(source, length)：ta.RMA(14)。也是 TA-Lib 的
// SMMA / Wilder MA。cinar 的 Rma 与 Smma 是同一个东西。
//
// 默认使用 SrcClose；要指定其他源传第二个参数，例如：
//
//	rma, _ := ta.RMA(14)           // 收盘价
//	rma, _ := ta.RMA(7, SrcVolume) // 成交量
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做常数次运算，全程零分配。
//
// 窗口内不足 n 根时返回 0 且不报错（和 SMA / ATR 未满窗记 0 一致）；
// 要判断值是否有效，看窗口长度是否 >= n。
func (t *Ta) RMA(n int, src ...string) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.rmaParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// SMMA 是 RMA 的别名。
//
// 两者公式、初值、暖机完全相同，唯一差别是 cinar 给的默认周期不同
// （Smma 默认 7、Rma 默认 20）—— 本包一律要求显式传周期，所以这里直接转发。
func (t *Ta) SMMA(n int, src ...string) (float64, error) {
	return t.RMA(n, src...)
}

// rmaParam 取出（或惰性创建）某个 (周期, 价格源) 组合的状态。
func (t *Ta) rmaParam(n int, src string) *rmaParam {
	for _, p := range t.rmaParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := &rmaParam{n: n, src: src, ck: -1}
	t.rmaParams = append(t.rmaParams, p)
	return p
}
