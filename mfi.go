package main

// mfiParam 是一个具体周期 n 的 MFI 运行状态。
//
// MFI（Money Flow Index，资金流量指标）是"带成交量的 RSI"：用典型价格的
// 涨跌方向把资金流分成正负两堆，再比它们的窗口和。
//
//	TP_i  = (High + Low + Close) / 3
//	raw_i = TP_i · Volume_i
//	m_i   = sign(TP_i - TP_{i-1}) · raw_i      ← 典型价不变时 m = 0，两边都不进
//	pos   = Σ_n max(m, 0)
//	neg   = Σ_n max(-m, 0)
//	MFI   = 100 · pos / (pos + neg)
//
// 写成 100·pos/(pos+neg) 而不是 100 - 100/(1 + pos/neg)：两者等价，但前者在
// neg == 0（连续上涨）时自然给出 100，不需要为除零单独分支，也少一次除法 ——
// 与 rsiParam 的处理方式一致。
//
// 状态是 O(n)：两个 winSum 加前一根的典型价，n=14 时约 150 B。
type mfiParam struct {
	n int

	pos winSum // Σ max(m, 0)
	neg winSum // Σ max(-m, 0)

	prevTP  float64
	hasPrev bool

	val float64
	ck  int64
}

func newMFIParam(n int) *mfiParam {
	return &mfiParam{n: n, pos: newWinSum(n), neg: newWinSum(n), ck: -1}
}

func (p *mfiParam) reset() {
	p.pos.reset()
	p.neg.reset()
	p.prevTP = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *mfiParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	tp := (k.High + k.Low + k.Close) / 3

	if !p.hasPrev {
		p.prevTP, p.hasPrev = tp, true
		p.ck = g
		return
	}
	raw := tp * k.Volume
	m := 0.0
	switch {
	case tp > p.prevTP:
		m = raw
	case tp < p.prevTP:
		m = -raw
	}
	p.prevTP = tp

	posSum := p.pos.push(max(m, 0), g)
	negSum := p.neg.push(max(-m, 0), g)

	if total := posSum + negSum; total > 0 {
		p.val = 100 * posSum / total
	} else {
		// 窗口内典型价一次都没动过（或成交量为 0）：数学上是 0/0，
		// 取中性值 50（既不超买也不超卖），保证返回值始终是有限数。
		p.val = 50
	}
	p.ck = g
}

func (p *mfiParam) advance(t *Ta, upto int64) {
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

// MFI 返回最新一根 K 线的资金流量指标，取值 0–100。
//
// 对应 cinar 的 volume.Mfi（默认 14）。典型用法 ta.MFI(14)。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。
//
// 窗口内不足 n+1 根时窗口和还没攒满，返回 0 且不报错（与 RSI 未满窗记 0 一致）。
func (t *Ta) MFI(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.mfiParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) mfiParam(n int) *mfiParam {
	for _, p := range t.mfiParams {
		if p.n == n {
			return p
		}
	}
	p := newMFIParam(n)
	t.mfiParams = append(t.mfiParams, p)
	return p
}
