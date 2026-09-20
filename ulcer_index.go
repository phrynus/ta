package main

import "math"

// ulcerParam 是一个具体周期 n 的 Ulcer 指数运行状态。
//
//	HighClosings = max_n(Close)
//	PD           = 100 · (Close - HighClosings) / HighClosings      ← 回撤，非正
//	UI           = sqrt( mean_n(PD²) )
//
// 对应 cinar 的 volatility.UlcerIndex（默认 14）。
//
// 两处与 cinar 一致、容易被忽略的地方：回撤是相对**滚动最高收盘价**（不是最高
// 价），并且乘了 100，所以 UI 本身也是百分数量纲。滚动最高为 0 时该根回撤记 0。
//
// 状态是 O(n)：一个 winExt（求滚动最高收盘）加一个 winSum（求 PD² 的均值），
// n=14 时约 280 B。
type ulcerParam struct {
	n int

	hi winExt
	sq winSum

	val float64
	ck  int64
}

func newUlcerParam(n int) *ulcerParam {
	return &ulcerParam{n: n, hi: newWinExt(n), sq: newWinSum(n), ck: -1}
}

func (p *ulcerParam) reset() {
	p.hi.reset()
	p.sq.reset()
	p.val = 0
	p.ck = -1
}

func (p *ulcerParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.hi.push(k.Close, g)

	pd := 0.0
	if hc, ok := p.hi.max(); ok && hc > 0 {
		pd = 100 * (k.Close - hc) / hc
	}
	sqSum := p.sq.push(pd*pd, g)

	if !p.sq.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.val = math.Sqrt(sqSum / float64(p.n))
	p.ck = g
}

func (p *ulcerParam) advance(t *Ta, upto int64) {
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

// UlcerIndex 返回最新一根 K 线的 Ulcer 指数（百分数量纲，越小越平稳）。
//
// 对应 cinar 的 volatility.UlcerIndex（默认 14）。典型用法 ta.UlcerIndex(14)。
//
// 它衡量的是"持有期间平均要忍受多深的回撤"：把每根相对滚动最高收盘的回撤平方
// 后取均值再开方，所以深而久的回撤惩罚最重，而 V 形快速恢复的惩罚较轻 ——
// 这正是它比标准差更贴近交易体验的地方（标准差对上涨和下跌一视同仁）。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。窗口内不足 2n-1 根时返回 0，不报错（滚动最高与 PD² 的窗口要先后攒满）。
func (t *Ta) UlcerIndex(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.ulcerParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) ulcerParam(n int) *ulcerParam {
	for _, p := range t.ulcerParams {
		if p.n == n {
			return p
		}
	}
	p := newUlcerParam(n)
	t.ulcerParams = append(t.ulcerParams, p)
	return p
}
