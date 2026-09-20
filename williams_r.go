package main

// williamsParam 是一个具体周期 n 的威廉指标运行状态。
//
//	%R = (max_n(High) - Close) / (max_n(High) - min_n(Low)) * -100
//
// 对应 cinar 的 momentum.WilliamsR（默认 14）。
//
// 状态是 O(n)：两个 winExt，与 K 线根数无关。
type williamsParam struct {
	n int

	hi winExt
	lo winExt

	val float64
	ck  int64
}

func newWilliamsParam(n int) *williamsParam {
	return &williamsParam{n: n, hi: newWinExt(n), lo: newWinExt(n), ck: -1}
}

func (p *williamsParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.val = 0
	p.ck = -1
}

func (p *williamsParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.hi.push(k.High, g)
	p.lo.push(k.Low, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	if !okHi || !okLo {
		p.val = 0
		p.ck = g
		return
	}
	p.val = (hi - k.Close) / (hi - lo) * -100
	p.ck = g
}

func (p *williamsParam) advance(t *Ta, upto int64) {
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

// WilliamsR 返回最新一根 K 线的威廉指标，取值约 -100 – 0。
//
// 对应 cinar 的 momentum.WilliamsR（默认 14）。典型用法 ta.WilliamsR(14)。
//
// 它和 Stochastic 是同一份信息的镜像：%R = %K - 100，所以超买在 -20 以上、
// 超卖在 -80 以下。好处是阈值方向和直觉一致（越接近 0 越强），不用记"高是超买"。
//
// 与 cinar 一致，分母为 0（窗口内完全平盘）时**不做兜底**，会得到 NaN ——
// 这是全包唯一保留 NaN 的地方（Stochastic 族在这同一情形下取 50）。
//
// 窗口内不足 n 根时返回 0，不报错。
func (t *Ta) WilliamsR(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.williamsParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) williamsParam(n int) *williamsParam {
	for _, p := range t.williamsParams {
		if p.n == n {
			return p
		}
	}
	p := newWilliamsParam(n)
	t.williamsParams = append(t.williamsParams, p)
	return p
}
