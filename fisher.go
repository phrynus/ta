package main

import "math"

// fisherParam 是一个具体周期 n 的简化版费雪变换运行状态。
//
//	x = 2·(Close - min_n(Close)) / (max_n(Close) - min_n(Close)) - 1
//	x 截断到 [-0.999, 0.999]
//	Fisher = 0.5·ln((1+x)/(1-x))              ← **没有递归平滑**
//
// 对应 cinar 的 momentum.Fisher（默认 10）。
//
// 注意它是**非递归的简化版**，输出与 TradingView / TA-Lib 的 Fisher Transform
// 不一致；要那一版用 EhlersFisher。除了递归与否，价格源也不同：这里是收盘价，
// EhlersFisher 用的是 (High+Low)/2。
//
// 状态是 O(n)：一个 winExt 加一个标量。
type fisherParam struct {
	n  int
	hi winExt

	val float64
	ck  int64
}

func newFisherParam(n int) *fisherParam {
	return &fisherParam{n: n, hi: newWinExt(n), ck: -1}
}

func (p *fisherParam) reset() {
	p.hi.reset()
	p.val = 0
	p.ck = -1
}

func (p *fisherParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].Close
	p.hi.push(v, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.hi.min()
	x := 0.0
	if okHi && okLo && hi > lo {
		x = 2*(v-lo)/(hi-lo) - 1
	}
	if x > fisherClamp {
		x = fisherClamp
	} else if x < -fisherClamp {
		x = -fisherClamp
	}
	p.val = 0.5 * math.Log((1+x)/(1-x))
	p.ck = g
}

func (p *fisherParam) advance(t *Ta, upto int64) {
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

// Fisher 返回最新一根 K 线的简化版费雪变换（非递归，收盘价口径）。
//
// 对应 cinar 的 momentum.Fisher（默认 10）。典型用法 ta.Fisher(10)。
// 想要与 TradingView 一致的递推版用 EhlersFisher。
//
// 因为只做一次 ln、没有平滑，它对窗口里的一根异常值极其敏感，读数的绝对值
// 没有太大意义，主要看它穿越 0 轴的方向和斜率。
//
// 窗口内不足 n 根时 x 取 0（区间的中性位置），此时 Fisher = 0，不报错。
func (t *Ta) Fisher(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.fisherParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) fisherParam(n int) *fisherParam {
	for _, p := range t.fisherParams {
		if p.n == n {
			return p
		}
	}
	p := newFisherParam(n)
	t.fisherParams = append(t.fisherParams, p)
	return p
}
