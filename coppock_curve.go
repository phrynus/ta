package main

// coppockParam 是一个具体 (ROC1, ROC2, WMA) 组合的 Coppock 曲线运行状态。
//
//	CC = WMA_m( 100·ROC_r1(Close) + 100·ROC_r2(Close) )
//
// 对应 cinar 的 momentum.CoppockCurve（默认 14 / 11 / 10）。两个 ROC 取一长一短
// （原设计是 14 个月 + 11 个月）相加再平滑，设计目的是抓"月线级别的大底"。
//
// 与 cinar 的一处差别：cinar 的 Roc 返回**比率**（不乘 100），Coppock 里再乘 100
// 把它变回百分数；本包直接在这里乘 100，所以最终量纲与经典 Coppock 一致。
//
// 状态是 O(r1 + r2 + m)：两个 winRing 存历史收盘、一个 wmaSeries 做加权平滑。
type coppockParam struct {
	r1, r2, m int

	r1Ring winRing
	r2Ring winRing
	wma    wmaSeries

	val float64
	ck  int64
}

func newCoppockParam(r1, r2, m int) *coppockParam {
	return &coppockParam{
		r1:     r1,
		r2:     r2,
		m:      m,
		r1Ring: newWinRing(r1 + 1),
		r2Ring: newWinRing(r2 + 1),
		wma:    newWMASeries(m),
		ck:     -1,
	}
}

func (p *coppockParam) reset() {
	p.r1Ring.reset()
	p.r2Ring.reset()
	p.wma.reset()
	p.val = 0
	p.ck = -1
}

func (p *coppockParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	// 两个 ROC 各自需要 r 根之前的价格；都就绪才输出（与 cinar 把两条流对齐到
	// max(r1, r2) 再相加等价）。
	ready := p.r1Ring.ready() && p.r2Ring.ready()
	sum := 0.0
	if ready {
		if base := p.r1Ring.at(g, p.r1); base != 0 {
			sum += 100 * (close - base) / base
		}
		if base := p.r2Ring.at(g, p.r2); base != 0 {
			sum += 100 * (close - base) / base
		}
	}
	p.r1Ring.push(close, g)
	p.r2Ring.push(close, g)

	if !ready {
		p.val = 0
		p.ck = g
		return
	}
	p.val = p.wma.push(sum, g)
	p.ck = g
}

func (p *coppockParam) advance(t *Ta, upto int64) {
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

// CoppockCurve 返回最新一根 K 线的 Coppock 曲线。
//
// 对应 cinar 的 momentum.CoppockCurve（默认 14 / 11 / 10）。
// 典型用法 ta.CoppockCurve(14, 11, 10)。
//
// 它是**长周期抄底**工具：零轴上穿视为长期买入信号（原设计用于月线图，
// 所谓"只买不卖"的指标）。用在分钟/小时线上会因为周期太短而噪声很大，
// 参数要跟着放大到同量级的根数。
//
// 窗口内不足 max(r1,r2)+m 根时返回 0，不报错。
func (t *Ta) CoppockCurve(r1, r2, m int) (float64, error) {
	if r1 < 1 || r2 < 1 || m < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.coppockParam(r1, r2, m)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) coppockParam(r1, r2, m int) *coppockParam {
	for _, p := range t.coppockParams {
		if p.r1 == r1 && p.r2 == r2 && p.m == m {
			return p
		}
	}
	p := newCoppockParam(r1, r2, m)
	t.coppockParams = append(t.coppockParams, p)
	return p
}
