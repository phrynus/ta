package main

import "math"

// cciParam 是一个具体周期 n 的 CCI 运行状态。
//
//	TP = (High + Low + Close) / 3
//	MA = SMA_n(TP)
//	MD = SMA_n(|TP - MA|)        ← 注意是**对 MA 序列再做一次 SMA**
//	CCI = (TP - MA) / (0.015 · MD)
//
// 对应 cinar 的 trend.Cci（默认 20）。系数 0.015 是 Lambert 定下的常数，
// 作用是让 CCI 大致落在 ±100 区间内。
//
// 与教科书写法的一处差别（照抄 cinar）：MD 不是"用当前的 MA 去量同一窗口里
// 所有 TP 的平均绝对偏差"，而是把每一根的 |TP_i - MA_i| 先算成一条序列，
// 再对这条序列取 n 期 SMA。两者在窗口对齐的细节上不同，暖机期也因此变成
// 2n-2（要等 MA 与 MD 两个窗口先后攒满）。
//
// 状态是 O(n)：两个 winSum 串起来，n=20 时 320 B。
type cciParam struct {
	n int

	tpSum winSum // Σ TP → MA
	mdSum winSum // Σ |TP - MA| → MD

	tp float64 // 当前根的典型价
	ma float64 // 当前根的 MA

	val float64
	ck  int64
}

func newCCIParam(n int) *cciParam {
	return &cciParam{n: n, tpSum: newWinSum(n), mdSum: newWinSum(n), ck: -1}
}

func (p *cciParam) reset() {
	p.tpSum.reset()
	p.mdSum.reset()
	p.tp = 0
	p.ma = 0
	p.val = 0
	p.ck = -1
}

func (p *cciParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	tp := (k.High + k.Low + k.Close) / 3

	tpSum := p.tpSum.push(tp, g)
	ma := 0.0
	if p.tpSum.ready() {
		ma = tpSum / float64(p.n)
	}
	p.tp, p.ma = tp, ma

	dev := tp - ma
	if !p.tpSum.ready() {
		dev = 0 // MA 未就绪时偏差没有意义，不污染 MD 窗口
	}
	mdSum := p.mdSum.push(math.Abs(dev), g)

	if !p.mdSum.ready() || mdSum == 0 {
		p.val = 0
		p.ck = g
		return
	}
	p.val = (tp - ma) / (0.015 * mdSum / float64(p.n))
	p.ck = g
}

func (p *cciParam) advance(t *Ta, upto int64) {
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

// CCI 返回最新一根 K 线的顺势指标。
//
// 对应 cinar 的 trend.Cci（默认 20）。典型用法 ta.CCI(20)。
//
// 它没有上下界：±100 是"常态区间"的经验边界，突破 ±100 表示价格偏离均值
// 超过了一个"标准幅度"。用在震荡市里做反转、趋势市里做突破确认都可以，
// 但两种用法要配不同的阈值。
//
// 窗口内不足 2n-2 根时返回 0，不报错。
func (t *Ta) CCI(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.cciParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) cciParam(n int) *cciParam {
	for _, p := range t.cciParams {
		if p.n == n {
			return p
		}
	}
	p := newCCIParam(n)
	t.cciParams = append(t.cciParams, p)
	return p
}
