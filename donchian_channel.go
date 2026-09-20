package main

// donchianParam 是一个具体周期 n 的 Donchian 通道运行状态。
//
//	Upper  = max_n(High)
//	Lower  = min_n(Low)
//	Middle = (Upper + Lower) / 2
//
// 对应 cinar 的 volatility.DonchianChannel（默认 20，只吃 highs/lows 两路）。
//
// 两个极值窗口各用一份 winExt（每根扫 n 个槽，极值不可减）；状态 O(n)，
// n=20 时 320 B，与 K 线根数无关。
type donchianParam struct {
	n int

	hi winExt
	lo winExt

	val BandsValue
	ck  int64
}

func newDonchianParam(n int) *donchianParam {
	return &donchianParam{n: n, hi: newWinExt(n), lo: newWinExt(n), ck: -1}
}

func (p *donchianParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.val = BandsValue{}
	p.ck = -1
}

func (p *donchianParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.hi.push(k.High, g)
	p.lo.push(k.Low, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	if !okHi || !okLo {
		p.val = BandsValue{}
		p.ck = g
		return
	}
	p.val = BandsValue{Upper: hi, Middle: (hi + lo) / 2, Lower: lo}
	p.ck = g
}

func (p *donchianParam) advance(t *Ta, upto int64) {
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

// DonchianChannel 返回最新一根 K 线的 Donchian 通道三条线。
//
// 对应 cinar 的 volatility.DonchianChannel（默认 20）：上轨是 n 根最高价、
// 下轨是 n 根最低价、中轨是两者中点。它是"通道突破"类策略的原料。
//
// 与布林带的分工：布林带的上下轨是统计量（标准差），Donchian 是极值，
// 所以 Donchian 的通道宽度只由"有没有创新高/新低"决定，更贴近突破的定义。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 每根只做一次 O(n) 极值扫描，全程零分配。
// 窗口内不足 n 根时三条线都是 0，不报错。
func (t *Ta) DonchianChannel(n int) (BandsValue, error) {
	if n < 1 {
		return BandsValue{}, errBadParams
	}
	if t.count == 0 {
		return BandsValue{}, errNoData
	}

	p := t.donchianParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) donchianParam(n int) *donchianParam {
	for _, p := range t.donchianParams {
		if p.n == n {
			return p
		}
	}
	p := newDonchianParam(n)
	t.donchianParams = append(t.donchianParams, p)
	return p
}
