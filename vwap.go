package main

// vwapParam 是一个具体周期 n 的 VWAP 运行状态。
//
// 注意 cinar 的 Vwap 是**窗口型**，不是常见的"日内累计型"（不以交易日重置）：
//
//	VWAP = Σ_n(Close · Volume) / Σ_n(Volume)
//
// 分子分母各一个 winSum，每根 O(1)，状态 O(n)（n=14 时约 230 B）。
//
// 窗口成交量和为 0 时沿用上一个有效的 VWAP（carry forward），而不是记 0 ——
// 这一点与 cinar 的实现一致（它明确不用 0 兜底）；在第一个有效窗口之前返回 0。
type vwapParam struct {
	n int

	num winSum // Σ Close·Volume
	den winSum // Σ Volume

	val    float64
	hasVal bool
	ck     int64
}

func newVWAPParam(n int) *vwapParam {
	return &vwapParam{n: n, num: newWinSum(n), den: newWinSum(n), ck: -1}
}

func (p *vwapParam) reset() {
	p.num.reset()
	p.den.reset()
	p.val = 0
	p.hasVal = false
	p.ck = -1
}

func (p *vwapParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.num.push(k.Close*k.Volume, g)
	den := p.den.push(k.Volume, g)

	if den != 0 {
		p.val = p.num.sum / den
		p.hasVal = true
	}
	// den == 0：沿用上一个有效值（首个有效窗口之前 p.val 保持 0）。
	p.ck = g
}

func (p *vwapParam) advance(t *Ta, upto int64) {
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

// VWAP 返回最新一根 K 线的成交量加权平均价。
//
// 对应 cinar 的 volume.Vwap（默认 14）。典型用法 ta.VWAP(14)。
//
// 价格源是**收盘价**（不是典型价），与 cinar 一致；窗口内成交量之和为 0 时
// 沿用上一个有效值。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。窗口内不足 n 根时返回的是部分窗口的加权均价（分子分母同窗，
// 比值自洽）。
func (t *Ta) VWAP(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.vwapParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) vwapParam(n int) *vwapParam {
	for _, p := range t.vwapParams {
		if p.n == n {
			return p
		}
	}
	p := newVWAPParam(n)
	t.vwapParams = append(t.vwapParams, p)
	return p
}
