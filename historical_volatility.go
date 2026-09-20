package main

// hvParam 是一个具体周期 n 的历史波动率运行状态。
//
//	r_i = (Close_i - Close_{i-1}) / Close_{i-1}
//	HV  = 总体标准差_n(r)
//
// 对应 cinar 的 volatility.HistoricalVolatility（默认 21）。注意它是**小数**
// 不是百分比（cinar 不乘 100），也**没有年化**（年化是 AHV 的事）。
//
// 收益率序列不在 K 线上，所以用 stdevSeries（收派生值）而不是 stdevParam。
// 状态是 O(n)，与 K 线根数无关。
type hvParam struct {
	n int

	sd stdevSeries

	prevClose float64
	hasPrev   bool

	val float64
	ck  int64
}

func newHVParam(n int) *hvParam {
	return &hvParam{n: n, sd: newStdevSeries(n), ck: -1}
}

func (p *hvParam) reset() {
	p.sd.reset()
	p.prevClose = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *hvParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		// 窗口最早的一根拿不到前收，收益率无从定义：跳过这一根。
		p.prevClose, p.hasPrev = k.Close, true
		p.ck = g
		return
	}
	r := 0.0
	if p.prevClose != 0 {
		r = (k.Close - p.prevClose) / p.prevClose
	}
	p.prevClose = k.Close
	p.val = p.sd.push(r, g)
	p.ck = g
}

func (p *hvParam) advance(t *Ta, upto int64) {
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

// HistoricalVolatility 返回最新一根 K 线的历史波动率（收益率的标准差，小数）。
//
// 对应 cinar 的 volatility.HistoricalVolatility（默认 21）。它是收益率序列的
// 总体标准差：0.02 表示这一段的收益率波动约 2%。**不乘 100、不年化**。
//
// 与 ATR 的分工：ATR 是价格量纲（跟着标的价位走，BTC 的 ATR 和 ETH 的没法比），
// HV 是比率量纲（可跨标的比较）。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。窗口内不足 n+1 根时返回 0，不报错。
func (t *Ta) HistoricalVolatility(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.hvParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) hvParam(n int) *hvParam {
	for _, p := range t.hvParams {
		if p.n == n {
			return p
		}
	}
	p := newHVParam(n)
	t.hvParams = append(t.hvParams, p)
	return p
}
