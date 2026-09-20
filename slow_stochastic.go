package main

// slowStochParam 是一个具体 (极值周期, K 周期, D 周期) 组合的慢速随机运行状态。
//
//	FastK = (v - min_n(v)) / (max_n(v) - min_n(v)) * 100
//	SlowK = SMA_k(FastK)
//	SlowD = SMA_d(SlowK)
//
// 对应 cinar 的 trend.SlowStochastic（默认 10 / 3 / 3）。它是 Stochastic 的
// 平滑版：%K 先被平滑一次（这一步等价于把快速 %K 变成慢速 %K），假信号更少、
// 代价是拐点更滞后。
//
// 状态是 O(n + k + d)：两个 winExt 加两个 winSum。
type slowStochParam struct {
	n, k, d int

	hi winExt
	lo winExt
	ks winSum // Σ FastK
	ds winSum // Σ SlowK

	val StochValue
	ck  int64
}

func newSlowStochParam(n, k, d int) *slowStochParam {
	return &slowStochParam{
		n:  n,
		k:  k,
		d:  d,
		hi: newWinExt(n),
		lo: newWinExt(n),
		ks: newWinSum(k),
		ds: newWinSum(d),
		ck: -1,
	}
}

func (p *slowStochParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.ks.reset()
	p.ds.reset()
	p.val = StochValue{}
	p.ck = -1
}

func (p *slowStochParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].Close
	p.hi.push(v, g)
	p.lo.push(v, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	fastK := stochK(v, hi, lo, okHi && okLo)

	kSum := p.ks.push(fastK, g)
	slowK := 0.0
	if p.ks.ready() {
		slowK = kSum / float64(p.k)
	}
	dSum := p.ds.push(slowK, g)
	slowD := 0.0
	if p.ds.ready() {
		slowD = dSum / float64(p.d)
	}
	p.val = StochValue{K: slowK, D: slowD}
	p.ck = g
}

func (p *slowStochParam) advance(t *Ta, upto int64) {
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

// SlowStochastic 返回最新一根 K 线的慢速随机指标 Slow %K / Slow %D（单序列版）。
//
// 对应 cinar 的 trend.SlowStochastic（默认 10 / 3 / 3）。
// 典型用法 ta.SlowStochastic(10, 3, 3)。
//
// 与 Stochastic 的关系：SlowStochastic(n, k, d) 在 k=1 时退化成 Stochastic(n, d)。
// 经典用法里 k=3、d=3，等价于"快速 %K 先做 3 期平均再取 3 期平均"，所以
// SlowK 就是常见软件里的 "%K"，SlowD 就是 "%D"。
//
// 窗口内不足 n+k+d-2 根时两条线都不完整（未攒满的平滑窗口记 0），不报错。
func (t *Ta) SlowStochastic(n, k, d int) (StochValue, error) {
	if n < 1 || k < 1 || d < 1 {
		return StochValue{}, errBadParams
	}
	if t.count == 0 {
		return StochValue{}, errNoData
	}

	p := t.slowStochParam(n, k, d)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) slowStochParam(n, k, d int) *slowStochParam {
	for _, p := range t.slowStochParams {
		if p.n == n && p.k == k && p.d == d {
			return p
		}
	}
	p := newSlowStochParam(n, k, d)
	t.slowStochParams = append(t.slowStochParams, p)
	return p
}
