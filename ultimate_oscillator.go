package main

// uoParam 是一个具体 (短, 中, 长) 组合的终极摆动运行状态。
//
// UO（Ultimate Oscillator，终极摆动）用三个时间尺度同时衡量买压占真实波幅的
// 比例，再加权合成：
//
//	priorClose = 前一根收盘
//	BP = Close - min(Low, priorClose)
//	TR = max(High, priorClose) - min(Low, priorClose)
//	Avg_n = Σ_n(BP) / Σ_n(TR)
//	UO    = 100 · (4·Avg_short + 2·Avg_medium + 1·Avg_long) / 7
//
// 对应 cinar 的 momentum.UltimateOscillator（默认 7 / 14 / 28，权重 4/2/1，
// 除数是 7 也就是权重和）。
//
// 三个尺度一起看的好处是：短周期提前给信号、长周期确认，避免了单周期指标在
// 趋势里的"钝化"——这是 Williams 设计它的初衷。
//
// 状态是 O(short + medium + long)：六个 winSum，默认参数下约 400 B。
type uoParam struct {
	short, medium, long int

	shortBP, shortTR   winSum
	mediumBP, mediumTR winSum
	longBP, longTR     winSum

	prevClose float64
	hasPrev   bool

	val float64
	ck  int64
}

func newUOParam(short, medium, long int) *uoParam {
	return &uoParam{
		short:    short,
		medium:   medium,
		long:     long,
		shortBP:  newWinSum(short),
		shortTR:  newWinSum(short),
		mediumBP: newWinSum(medium),
		mediumTR: newWinSum(medium),
		longBP:   newWinSum(long),
		longTR:   newWinSum(long),
		ck:       -1,
	}
}

func (p *uoParam) reset() {
	p.shortBP.reset()
	p.shortTR.reset()
	p.mediumBP.reset()
	p.mediumTR.reset()
	p.longBP.reset()
	p.longTR.reset()
	p.prevClose = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *uoParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		// 窗口最早的一根拿不到前收，BP/TR 无从定义：跳过这一根。
		p.prevClose, p.hasPrev = k.Close, true
		p.ck = g
		return
	}
	low := min(k.Low, p.prevClose)
	bp := k.Close - low
	tr := max(k.High, p.prevClose) - low
	p.prevClose = k.Close

	p.shortBP.push(bp, g)
	p.shortTR.push(tr, g)
	p.mediumBP.push(bp, g)
	p.mediumTR.push(tr, g)
	longBP := p.longBP.push(bp, g)
	longTR := p.longTR.push(tr, g)

	if !p.longBP.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.val = 100 * (4*avgOf(p.shortBP.sum, p.shortTR.sum) +
		2*avgOf(p.mediumBP.sum, p.mediumTR.sum) +
		1*avgOf(longBP, longTR)) / 7
	p.ck = g
}

// avgOf 返回 ΣBP / ΣTR；分母为 0（完全平盘）时取 0.5 中性值
// （与 cinar 的兜底一致，这样全平市场的 UO 落在 50 附近）。
func avgOf(bpSum, trSum float64) float64 {
	if trSum == 0 {
		return 0.5
	}
	return bpSum / trSum
}

func (p *uoParam) advance(t *Ta, upto int64) {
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

// UltimateOscillator 返回最新一根 K 线的终极摆动，取值 0–100。
//
// 对应 cinar 的 momentum.UltimateOscillator（默认 7 / 14 / 28）。
// 典型用法 ta.UltimateOscillator(7, 14, 28)。
//
// 经典用法是看**背离**：价格新高而 UO 没跟上，说明推动力在衰减。用固定阈值
// （如 70/30）效果一般，因为它同时混合了三个尺度、波动被摊平。
//
// 窗口内不足 long+1 根时返回 0，不报错。
func (t *Ta) UltimateOscillator(short, medium, long int) (float64, error) {
	if short < 1 || medium < 1 || long < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.uoParam(short, medium, long)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) uoParam(short, medium, long int) *uoParam {
	for _, p := range t.uoParams {
		if p.short == short && p.medium == medium && p.long == long {
			return p
		}
	}
	p := newUOParam(short, medium, long)
	t.uoParams = append(t.uoParams, p)
	return p
}
