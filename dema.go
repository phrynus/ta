package main

// demaParam 是一个具体 (一级周期, 二级周期) 组合的 DEMA 运行状态。
//
//	EMA1 = EMA_n1(Close)
//	EMA2 = EMA_n2(EMA1)
//	DEMA = 2·EMA1 - EMA2
//
// 对应 cinar 的 trend.Dema（默认两级都是 20）。两级的周期可以不同
// （cinar 的文档示例就是 10/16）。
//
// 原理：EMA 的滞后大致正比于周期，所以"2E1 - E2"这一步等于把滞后反向推回去
// 一部分，因此 DEMA 比同周期 EMA 更贴价、拐点更早（滞后约减半），代价是
// 假信号更多。
//
// 复用：第一级 EMA(n1, close) 直接指向 t.emaParams 里那个共享实例 ——
// 所以 Ta.EMA(n1) 与 DEMA(n1, n2) 读到的是同一条平滑。第二级收的是第一级的
// 输出、不是 K 线，永远是本组合私有的。
//
// 状态是常数大小（约 130 B），与 K 线根数无关。
type demaParam struct {
	n1, n2 int

	first  emaLeg   // 第一级：复用共享 EMA
	second emaParam // 第二级：私有

	val float64
	ck  int64
}

func newDEMAParam(t *Ta, n1, n2 int) *demaParam {
	p := &demaParam{
		n1:     n1,
		n2:     n2,
		first:  newEMALeg(t, n1, SrcClose),
		second: emaParam{alpha: 2.0 / float64(n2+1), ck: -1},
		ck:     -1,
	}
	// 让 first 指向共享实例：初值只在一处定义，Ta.Reset 走的也是这一份。
	p.reset()
	return p
}

func (p *demaParam) reset() {
	p.first.reset()
	p.second.reset()
	p.val = 0
	p.ck = -1
}

func (p *demaParam) bar(t *Ta, g int64) {
	p.second.next(p.first.val(), g)
	p.val = 2*p.first.val() - p.second.val
}

func (p *demaParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	p.first.prepare(start)

	for g := start; g <= upto; g++ {
		p.first.drive(t.bars[t.slot(g)].Close, g)
		p.bar(t, g)
	}
	p.ck = upto
}

// DEMA 返回最新一根 K 线的双指数移动平均。
//
// 对应 cinar 的 trend.Dema（默认 20 / 20）。典型用法 ta.DEMA(20, 20)。
//
// 与 EMA 的分工：同样的周期下 DEMA 更快、更贴价，所以要么用它换更早的信号，
// 要么用它配更长的周期换同样的滞后但更小的噪声。
//
// 复用 EMA(n1) 的共享状态（见 demaParam 的说明）。
// 三条线从第一根起就有值，头 n1+n2 根处于暖机期。
func (t *Ta) DEMA(n1, n2 int) (float64, error) {
	if n1 < 1 || n2 < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.demaParam(n1, n2)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) demaParam(n1, n2 int) *demaParam {
	for _, p := range t.demaParams {
		if p.n1 == n1 && p.n2 == n2 {
			return p
		}
	}
	p := newDEMAParam(t, n1, n2)
	t.demaParams = append(t.demaParams, p)
	return p
}
