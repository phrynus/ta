package main

// stochOscParam 是一个具体 (极值周期, D 周期) 组合的随机摆动运行状态（HLC 三价版）。
//
//	%K = (Close - min_n(Low)) / (max_n(High) - min_n(Low)) * 100
//	%D = SMA_d(%K)
//
// 对应 cinar 的 momentum.StochasticOscillator（默认极值周期 14、%D 周期 3）。
//
// 与单序列版 Stochastic 的差别就在这里：窗口极值取的是**最高价/最低价**，
// 分子用的是收盘价，所以同一根 K 线内部的振幅也被算进去 —— 这也是各家软件里
// 最常见的那个随机指标定义。
//
// 状态是 O(n + d)：两个 winExt 加一个 winSum。
type stochOscParam struct {
	n, d int

	hi winExt
	lo winExt
	kd winSum

	val StochValue
	ck  int64
}

func newStochOscParam(n, d int) *stochOscParam {
	return &stochOscParam{n: n, d: d, hi: newWinExt(n), lo: newWinExt(n), kd: newWinSum(d), ck: -1}
}

func (p *stochOscParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.kd.reset()
	p.val = StochValue{}
	p.ck = -1
}

func (p *stochOscParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.hi.push(k.High, g)
	p.lo.push(k.Low, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	kv := stochK(k.Close, hi, lo, okHi && okLo)

	dSum := p.kd.push(kv, g)
	d := 0.0
	if p.kd.ready() {
		d = dSum / float64(p.d)
	}
	p.val = StochValue{K: kv, D: d}
	p.ck = g
}

func (p *stochOscParam) advance(t *Ta, upto int64) {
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

// StochasticOscillator 返回最新一根 K 线的随机摆动 %K / %D（HLC 三价版）。
//
// 对应 cinar 的 momentum.StochasticOscillator（默认 14 / 3）。
// 典型用法 ta.StochasticOscillator(14, 3)。
//
// 与 KDJ 的分工：KDJ 是"随机指标 + 2/3 递推平滑"，这个是不带额外递推的教科书版；
// 同一份行情上 KDJ 的 K 会比这里的 %K 更平滑、拐点更晚。
//
// 窗口内不足 n 根时 %K 记 50、%D 记 0，不报错。
func (t *Ta) StochasticOscillator(n, d int) (StochValue, error) {
	if n < 1 || d < 1 {
		return StochValue{}, errBadParams
	}
	if t.count == 0 {
		return StochValue{}, errNoData
	}

	p := t.stochOscParam(n, d)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) stochOscParam(n, d int) *stochOscParam {
	for _, p := range t.stochOscParams {
		if p.n == n && p.d == d {
			return p
		}
	}
	p := newStochOscParam(n, d)
	t.stochOscParams = append(t.stochOscParams, p)
	return p
}
