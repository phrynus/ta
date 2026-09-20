package main

// trimaParam 是一个具体周期 n 的 TRIMA 运行状态。
//
// TRIMA（Triangular Moving Average，三角移动平均）用**两次 SMA 串联**实现
// 一个三角形的权重分布：
//
//	n 为偶数：内层 p2 = n/2，外层 p1 = n/2 + 1
//	n 为奇数：内层 p2 = (n+1)/2，外层 p1 = (n+1)/2
//	TRIMA = SMA_p1( SMA_p2(Close) )
//
// 对应 cinar 的 trend.Trima（默认 15）。
//
// 为什么两次 SMA 等于三角权重：卷积两个矩形窗得到的就是三角窗。所以 TRIMA
// 的权重从两端向中间线性升到峰值 —— 它比 SMA 更平滑（中心权重更大），
// 但比 WMA 更"钝"（WMA 的权重是单调的，最新一根最大）。
//
// 状态是 O(n)：两个 winSum 串起来，n=15 时约 250 B。每根 O(1)。
type trimaParam struct {
	n      int
	p1, p2 int

	inner winSum
	outer winSum

	val float64
	ck  int64
}

func newTRIMAParam(n int) *trimaParam {
	var p1, p2 int
	if n%2 == 0 {
		p1, p2 = n/2+1, n/2
	} else {
		p1, p2 = (n+1)/2, (n+1)/2
	}
	return &trimaParam{
		n:     n,
		p1:    p1,
		p2:    p2,
		inner: newWinSum(p2),
		outer: newWinSum(p1),
		ck:    -1,
	}
}

func (p *trimaParam) reset() {
	p.inner.reset()
	p.outer.reset()
	p.val = 0
	p.ck = -1
}

func (p *trimaParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	innerSum := p.inner.push(close, g)
	inner := 0.0
	if p.inner.ready() {
		inner = innerSum / float64(p.p2)
	} else {
		// 内层没攒满时不该往外层写值（0 会污染外层的窗口和）。
		p.val = 0
		p.ck = g
		return
	}

	outerSum := p.outer.push(inner, g)
	if p.outer.ready() {
		p.val = outerSum / float64(p.p1)
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *trimaParam) advance(t *Ta, upto int64) {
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

// TRIMA 返回最新一根 K 线的三角移动平均。
//
// 对应 cinar 的 trend.Trima（默认 15）。典型用法 ta.TRIMA(15)。
//
// 与 SMA / WMA 的取舍：SMA 是矩形权重（各根等权）、WMA 是线性递增权重
// （最新一根最大）、TRIMA 是三角权重（中心最大、两端最小）。所以同样的
// "窗口长度"下，TRIMA 的等效平滑长度最长、拐点最滞后，但曲线最光滑。
//
// 窗口内不足 n-1 根时返回 0，不报错。
func (t *Ta) TRIMA(n int) (float64, error) {
	if n < 2 { // n=1 时内外层周期都会退化成 1，没有平滑意义
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.trimaParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) trimaParam(n int) *trimaParam {
	for _, p := range t.trimaParams {
		if p.n == n {
			return p
		}
	}
	p := newTRIMAParam(n)
	t.trimaParams = append(t.trimaParams, p)
	return p
}
