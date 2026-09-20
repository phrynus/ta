package main

// massParam 是一个具体 (EMA1, EMA2, 求和周期) 组合的 Mass Index 运行状态。
//
//	Range = High - Low
//	E1    = EMA_n1(Range)
//	E2    = EMA_n2(E1)
//	MI    = SUM_m( E1 / E2 )
//
// 对应 cinar 的 trend.MassIndex（默认 9 / 9 / 25）。Dorsey 的设计意图是探测
// "区间宽度的自我强化"：E1/E2 大于 1 说明近期区间在放大，连续 25 根维持在高位
// 就是"鼓包"（bulge），历史上常出现在反转前。
//
// 两条 EMA 的源都是派生序列（区间宽度、上一级 EMA），不在 K 线上，所以持有
// 私有的 emaParam，而不是复用 Ta.EMA 的共享状态。
//
// 与 cinar 一致，E1/E2 **不做除零保护**（E2 为 0 会得到 ±Inf 并污染求和窗口）；
// 正常情况下 E2 恒正，只有全零行情才会触发。
//
// 状态是常数大小 + 一个 m 槽 winSum，与 K 线根数无关。
type massParam struct {
	n1, n2, m int

	e1  emaParam
	e2  emaParam
	sum winSum // Σ E1/E2

	val float64
	ck  int64
}

func newMassParam(n1, n2, m int) *massParam {
	return &massParam{
		n1:  n1,
		n2:  n2,
		m:   m,
		e1:  emaParam{alpha: 2.0 / float64(n1+1), ck: -1},
		e2:  emaParam{alpha: 2.0 / float64(n2+1), ck: -1},
		sum: newWinSum(m),
		ck:  -1,
	}
}

func (p *massParam) reset() {
	p.e1.reset()
	p.e2.reset()
	p.sum.reset()
	p.val = 0
	p.ck = -1
}

func (p *massParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	p.e1.next(k.High-k.Low, g)
	p.e2.next(p.e1.val, g)

	ratio := 0.0
	if p.e2.val != 0 {
		ratio = p.e1.val / p.e2.val
	}
	sum := p.sum.push(ratio, g)

	if !p.sum.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.val = sum
	p.ck = g
}

func (p *massParam) advance(t *Ta, upto int64) {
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

// MassIndex 返回最新一根 K 线的 Mass Index。
//
// 对应 cinar 的 trend.MassIndex（默认 9 / 9 / 25）。
// 典型用法 ta.MassIndex(9, 9, 25)。
//
// 经典阈值：MI 上穿 27 后回落到 26.5 以下，视为反转信号（Dorsey 的"反转鼓包"）。
// 它不看方向，只提示"要变盘了"，具体往哪边要配合价格结构判断。
//
// 窗口内不足 n1+n2+m-3 根时返回 0，不报错。
func (t *Ta) MassIndex(n1, n2, m int) (float64, error) {
	if n1 < 1 || n2 < 1 || m < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.massParam(n1, n2, m)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) massParam(n1, n2, m int) *massParam {
	for _, p := range t.massParams {
		if p.n1 == n1 && p.n2 == n2 && p.m == m {
			return p
		}
	}
	p := newMassParam(n1, n2, m)
	t.massParams = append(t.massParams, p)
	return p
}
