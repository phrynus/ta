package main

// poParam 是一个具体周期 n 的投影摆动运行状态。
//
// PO（Projection Oscillator，投影摆动）先对 low / high 各做一条窗口回归，
// 把**斜率**当作"每根的预期位移"加到当根价格上，再取这些投影值的窗口极值：
//
//	m_low, m_high = MLS_n(low), MLS_n(high) 的斜率
//	PL = min_n(low  + m_low)
//	PH = max_n(high + m_high)
//	PO = 100 · (Close - PL) / (PH - PL)
//
// 对应 cinar 的 volatility.Po（默认 14）。注意它只加**斜率**（每根的增量），
// 不加 m·x+b 的完整外推值 —— 这一点与教科书的投影摆动不同，照抄 cinar。
//
// PH == PL（投影区间退化）时返回 50 中性值。
//
// 状态是 O(n)：两个 winOLS 加两个 winExt，n=14 时约 700 B。
type poParam struct {
	n int

	lowOLS  winOLS
	highOLS winOLS

	lowProj  winExt
	highProj winExt

	val float64
	ck  int64
}

func newPOParam(n int) *poParam {
	return &poParam{
		n:        n,
		lowOLS:   newWinOLS(n),
		highOLS:  newWinOLS(n),
		lowProj:  newWinExt(n),
		highProj: newWinExt(n),
		ck:       -1,
	}
}

func (p *poParam) reset() {
	p.lowOLS.reset()
	p.highOLS.reset()
	p.lowProj.reset()
	p.highProj.reset()
	p.val = 0
	p.ck = -1
}

func (p *poParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.lowOLS.push(k.Low, g)
	p.highOLS.push(k.High, g)

	// 回归窗口没攒满时斜率不可用，也不能往投影窗口里写值
	//（cinar 的 MLS 未满窗不输出，下游的 MovingMin/Max 自然收不到值）。
	if !p.lowOLS.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.lowProj.push(k.Low+p.lowOLS.slope(), g)
	p.highProj.push(k.High+p.highOLS.slope(), g)

	pl, okLo := p.lowProj.min()
	ph, okHi := p.highProj.max()
	if !okLo || !okHi || ph == pl {
		p.val = 50
		p.ck = g
		return
	}
	p.val = 100 * (k.Close - pl) / (ph - pl)
	p.ck = g
}

func (p *poParam) advance(t *Ta, upto int64) {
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

// PO 返回最新一根 K 线的投影摆动，取值约 0–100。
//
// 对应 cinar 的 volatility.Po（默认 14）。典型用法 ta.PO(14)。
//
// 与 Stochastic 的分工：Stochastic 用"价格在历史区间里的位置"衡量强弱，PO 用
// "回归斜率外推后的区间"衡量，所以它把趋势的斜率也算进了边界里 —— 在单边行情中
// 不会像 Stochastic 那样长期钝化在 0/100。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。窗口内不足 2(n-1)+1 根时返回 0，不报错。
func (t *Ta) PO(n int) (float64, error) {
	if n < 2 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.poParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) poParam(n int) *poParam {
	for _, p := range t.poParams {
		if p.n == n {
			return p
		}
	}
	p := newPOParam(n)
	t.poParams = append(t.poParams, p)
	return p
}
