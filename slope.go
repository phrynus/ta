package main

// slopeParam 是一个具体 (周期, 价格源) 组合的 Slope 运行状态。
//
//	Slope = (src_i - src_{i-n}) / n
//
// 对应 cinar 的 trend.Slope（默认 14）。
//
// 注意 cinar 的 Slope **不是回归斜率**，而是"n 根的净变化除以 n" —— 也就是
// 平均每根涨跌多少。想要回归斜率用 MLS 的 M 字段。cinar 的源码注释也确认了
// 这一点（它等价于 Change(c, n)/n）。
//
// 它是**绝对量**（价格量纲），不除原价、不乘 100，所以跨品种不可比。
//
// 状态是 O(n)：一个 n+1 槽 winRing，与 K 线根数无关。
type slopeParam struct {
	n   int
	src string

	ring winRing

	val float64
	ck  int64
}

func newSlopeParam(n int, src string) *slopeParam {
	return &slopeParam{n: n, src: src, ring: newWinRing(n + 1), ck: -1}
}

func (p *slopeParam) reset() {
	p.ring.reset()
	p.val = 0
	p.ck = -1
}

func (p *slopeParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].price(p.src)
	ready := p.ring.ready()
	base := p.ring.at(g, p.n)
	p.ring.push(v, g)

	if !ready {
		p.val = 0
		p.ck = g
		return
	}
	p.val = (v - base) / float64(p.n)
	p.ck = g
}

func (p *slopeParam) advance(t *Ta, upto int64) {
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

// Slope 返回最新一根 K 线的平均每根变化（价格量纲，不是回归斜率）。
//
// 对应 cinar 的 trend.Slope（默认 14）。典型用法 ta.Slope(14)。
//
// 与 ROC 的分工：ROC 是相对变化（可跨品种比较），Slope 是绝对变化
// （直接就是"每根平均涨跌多少钱"）。做固定金额的止损/加仓判断时用 Slope 更直接。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n+1 根时返回 0，不报错。
func (t *Ta) Slope(n int, src ...string) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.slopeParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) slopeParam(n int, src string) *slopeParam {
	for _, p := range t.slopeParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newSlopeParam(n, src)
	t.slopeParams = append(t.slopeParams, p)
	return p
}
