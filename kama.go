package main

import "math"

// kamaParam 是一个具体 (效率比周期, 快线周期, 慢线周期) 组合的 KAMA 运行状态。
//
//	ER = |c_i - c_{i-Er}| / Σ_{k=i-Er}^{i-1} |c_{k+1} - c_k|      ← 效率比 ∈ [0,1]
//	SC = ( ER·(fastSC - slowSC) + slowSC )²
//	KAMA = KAMA_prev + SC·(c_i - KAMA_prev)
//
// 其中 fastSC = 2/(fastPeriod+1)、slowSC = 2/(slowPeriod+1)。
//
// 对应 cinar 的 trend.Kama（默认 ErPeriod=10、FastScPeriod=2、SlowScPeriod=30）。
//
// 原理：ER 是"净位移 / 走过的总路程"，趋势干净时接近 1、来回震荡时接近 0。
// SC 用 ER 在慢线与快线之间插值，再平方放大差异 —— 于是趋势里它像短 EMA 一样
// 快、震荡里像长 EMA 一样钝。这正是"自适应"的含义。
//
// 初值：首个可用值直接取当时的收盘价（与 cinar 的"首值原值直出"一致，
// 不用 SMA 起头）。
//
// 状态是 O(n)：一个 n+1 槽 winRing（取 c_{i-Er}）加一个 n 槽 winSum（Σ|Δc|）。
type kamaParam struct {
	n              int
	fastSC, slowSC float64

	ring   winRing // 存历史收盘，用于取 Er 根之前的值
	absSum winSum  // Σ |Δc|

	prevClose float64
	hasPrev   bool

	val  float64
	init bool
	ck   int64
}

func newKAMAParam(n, fastPeriod, slowPeriod int) *kamaParam {
	return &kamaParam{
		n:      n,
		fastSC: 2.0 / float64(fastPeriod+1),
		slowSC: 2.0 / float64(slowPeriod+1),
		ring:   newWinRing(n + 1),
		absSum: newWinSum(n),
		ck:     -1,
	}
}

func (p *kamaParam) reset() {
	p.ring.reset()
	p.absSum.reset()
	p.prevClose = 0
	p.hasPrev = false
	p.val = 0
	p.init = false
	p.ck = -1
}

func (p *kamaParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	delta := 0.0
	if p.hasPrev {
		delta = math.Abs(close - p.prevClose)
	}
	p.prevClose, p.hasPrev = close, true

	absSum := p.absSum.push(delta, g)
	p.ring.push(close, g)

	if !p.ring.ready() || !p.absSum.ready() {
		p.val = 0
		p.ck = g
		return
	}

	// 效率比：分子是 Er 根的净位移，分母是同期的路程总和。
	er := 0.0
	if absSum != 0 {
		er = math.Abs(close-p.ring.at(g, p.n)) / absSum
	}
	sc := er*(p.fastSC-p.slowSC) + p.slowSC
	sc *= sc

	if !p.init {
		// 首个可用值直接取源值（cinar 的首值也是原值直出，不用 SMA 起头）。
		p.val = close
		p.init = true
	} else {
		p.val += sc * (close - p.val)
	}
	p.ck = g
}

func (p *kamaParam) advance(t *Ta, upto int64) {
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

// KAMA 返回最新一根 K 线的 Kaufman 自适应移动平均。
//
// 对应 cinar 的 trend.Kama（默认 10 / 2 / 30）。典型用法 ta.KAMA(10, 2, 30)。
//
// 三个参数的含义：n 是效率比的回看长度（越长越稳），fastPeriod / slowPeriod
// 是"趋势干净时"与"震荡时"分别退化成的 EMA 周期（越小越快）。
//
// 与所有固定周期均线的差别：KAMA 会在趋势里自动变快、在震荡里自动变慢，
// 所以它不需要你为一个品种挑周期 —— 代价是参数从 1 个变成 3 个。
//
// 窗口内不足 n+1 根时返回 0，不报错。
func (t *Ta) KAMA(n, fastPeriod, slowPeriod int) (float64, error) {
	if n < 1 || fastPeriod < 1 || slowPeriod < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.kamaParam(n, fastPeriod, slowPeriod)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) kamaParam(n, fastPeriod, slowPeriod int) *kamaParam {
	for _, p := range t.kamaParams {
		if p.n == n && p.fastSC == 2.0/float64(fastPeriod+1) && p.slowSC == 2.0/float64(slowPeriod+1) {
			return p
		}
	}
	p := newKAMAParam(n, fastPeriod, slowPeriod)
	t.kamaParams = append(t.kamaParams, p)
	return p
}
