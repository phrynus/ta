package main

// vptParam 是 VPT 的运行状态。
//
// VPT（Volume Price Trend，量价趋势）把每一根的成交量按**涨跌幅**缩放后累加：
//
//	term_i = Volume_i · (Close_i - Close_{i-1}) / Close_{i-1}
//	VPT    = Σ term
//
// 与 OBV 的差别：OBV 只看涨跌的符号，VPT 用涨跌的幅度加权，所以同样是上涨，
// 涨得多的那根贡献更大。
//
// 状态是常数大小（约 48 B），与 K 线根数无关。累计量：窗口左移不改已给出的值。
// VPT 没有参数组合，所以整个 Ta 只有一份状态，直接内嵌（同 obv / ad）。
type vptParam struct {
	val       float64
	hasPrev   bool
	prevClose float64
	ck        int64
}

func (p *vptParam) reset() {
	p.val = 0
	p.hasPrev = false
	p.prevClose = 0
	p.ck = -1
}

func (p *vptParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		p.prevClose, p.hasPrev = k.Close, true
		p.ck = g
		return
	}
	if p.prevClose != 0 {
		p.val += k.Volume * (k.Close - p.prevClose) / p.prevClose
	}
	p.prevClose = k.Close
	p.ck = g
}

func (p *vptParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// VPT 返回最新一根 K 线的量价趋势（累计值）。
//
// 对应 cinar 的 volume.Vpt（无参数）。它与 OBV 的分工见 vptParam 的说明。
//
// VPT 是绝对累计量、没有归一化，只有相对变化有意义：冷启动时把窗口最早一根
// 之前的 VPT 当作 0。窗口里的第一根只用于算变化量、不产生新值。
//
// 窗口为空时返回 errNoData。
func (t *Ta) VPT() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	if t.vpt.ck < t.g {
		t.vpt.advance(t, t.g)
	}
	return t.vpt.val, nil
}
