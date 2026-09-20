package main

// rocParam 是一个具体 (周期, 价格源) 组合的 ROC 运行状态。
//
//	ROC = (src_i - src_{i-n}) / src_{i-n}
//
// 对应 cinar 的 trend.Roc（默认 9）。**不乘 100** —— 返回的是比率
// （0.05 表示涨了 5%），这是 cinar 的口径，KST 与 Pring 特殊 K 都依赖它。
//
// 滞后恰为 n 根（不是 n-1）：第 g 根与第 g-n 根比。状态是 O(n)：一个 n+1 槽
// winRing 用来回读第 g-n 根的值。
type rocParam struct {
	n   int
	src string

	ring winRing

	val float64
	ck  int64
}

func newROCParam(n int, src string) *rocParam {
	return &rocParam{n: n, src: src, ring: newWinRing(n + 1), ck: -1}
}

func (p *rocParam) reset() {
	p.ring.reset()
	p.val = 0
	p.ck = -1
}

func (p *rocParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].price(p.src)
	ready := p.ring.ready()
	base := p.ring.at(g, p.n)
	p.ring.push(v, g)

	if !ready {
		p.val = 0
		p.ck = g
		return
	}
	if base != 0 {
		p.val = (v - base) / base
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *rocParam) advance(t *Ta, upto int64) {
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

// ROC 返回最新一根 K 线的变动率，**比率形式**（0.05 = 涨 5%）。
//
// 对应 cinar 的 trend.Roc（默认 9）。典型用法 ta.ROC(9)。
//
// 想要百分比形式自己乘 100；本包保留 cinar 的比率口径，是为了让 KST /
// PringsSpecialK / CoppockCurve 的量纲与 cinar 一致（它们内部都按比率处理）。
//
// 与 Momentum（价格差）的分工：ROC 是相对变化，可跨品种比较；价格差是绝对
// 变化，只在同一品种上有意义。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n+1 根时返回 0，不报错。前值为 0 时也返回 0（不做除零扩散）。
func (t *Ta) ROC(n int, src ...string) (float64, error) {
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

	p := t.rocParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) rocParam(n int, src string) *rocParam {
	for _, p := range t.rocParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newROCParam(n, src)
	t.rocParams = append(t.rocParams, p)
	return p
}
