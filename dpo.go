package main

// dpoParam 是一个具体周期 n 的 DPO 运行状态。
//
//	k   = n/2 + 1                       ← 整除
//	DPO = Close_i - SMA_n(i - k)        ← 当前价 减去 **k 根之前**的 SMA
//
// 对应 cinar 的 trend.Dpo（默认 20）。
//
// 与教科书写法的差别（cinar 的源码注释自称 approximation）：教科书是
// "k 根之前的收盘价 减去 k 根之前的 SMA"（把价格整体往回挪，从而剔除趋势），
// cinar 用的是"**当前**收盘价 减去 k 根之前的 SMA"。两者差一个 k 根的位移，
// 数值上会有一个随趋势漂移的偏移，但零轴穿越的位置基本一致。
//
// 状态是 O(n + k)：一个 n 槽 winSum 算 SMA，加一个 k+1 槽 winRing 把 SMA
// 序列延迟 k 根回读。
type dpoParam struct {
	n, k int

	sum winSum
	lag winRing // 存 SMA 序列，用于回读 k 根之前的值

	val float64
	ck  int64
}

func newDPOParam(n int) *dpoParam {
	k := n/2 + 1
	return &dpoParam{n: n, k: k, sum: newWinSum(n), lag: newWinRing(k + 1), ck: -1}
}

func (p *dpoParam) reset() {
	p.sum.reset()
	p.lag.reset()
	p.val = 0
	p.ck = -1
}

func (p *dpoParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	sum := p.sum.push(close, g)
	sma := 0.0
	if p.sum.ready() {
		sma = sum / float64(p.n)
	}
	p.lag.push(sma, g)

	// 只有 SMA 与延迟窗口都攒满才输出，否则记 0。
	if !p.sum.ready() || !p.lag.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.val = close - p.lag.at(g, p.k)
	p.ck = g
}

func (p *dpoParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	if p.ck >= 0 && start > p.ck+1 {
		p.reset()
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// DPO 返回最新一根 K 线的区间震荡指标（Detrended Price Oscillator）。
//
// 对应 cinar 的 trend.Dpo（默认 20，且周期 <= 1 时会被钳回 20）。
// 典型用法 ta.DPO(20)。
//
// 它的思路是"把趋势去掉，只留周期"：减去 k 根之前的均线等价于剔除掉这段
// 趋势的贡献，剩下的波动就是周期分量。所以它天生适合找周期的顶底，
// 不适合判断趋势方向 —— 零轴穿越只说明"相对 k 根前的均线是高还是低"。
//
// 窗口内不足 n+k 根时返回 0，不报错。
func (t *Ta) DPO(n int) (float64, error) {
	if n < 2 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.dpoParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) dpoParam(n int) *dpoParam {
	for _, p := range t.dpoParams {
		if p.n == n {
			return p
		}
	}
	p := newDPOParam(n)
	t.dpoParams = append(t.dpoParams, p)
	return p
}
