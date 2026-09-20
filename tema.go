package main

// temaParam 是一个具体 (三级周期) 组合的 TEMA 运行状态。
//
//	EMA1 = EMA_n1(Close)
//	EMA2 = EMA_n2(EMA1)
//	EMA3 = EMA_n3(EMA2)
//	TEMA = 3·EMA1 - 3·EMA2 + EMA3
//
// 对应 cinar 的 trend.Tema（默认三级都是 20）。三级周期允许各不相同。
//
// 与 DEMA 的关系：DEMA 是两级、系数 2/-1；TEMA 是三级、系数 3/-3/+1。
// 多一级换来更小的滞后，但也更容易过冲 —— 系数和的绝对值变大（3+3+1=7）
// 意味着对输入噪声的放大倍数也更大。
//
// 复用：第一级 EMA(n1, close) 指向 t.emaParams 里的共享实例，所以 Ta.EMA(n1)
// 与 TEMA(n1, n2, n3) 是同一条平滑。第二、三级收的是上一级的输出，私有。
//
// 状态是常数大小（约 190 B），与 K 线根数无关。
type temaParam struct {
	n1, n2, n3 int

	first  emaLeg
	second emaParam
	third  emaParam

	val float64
	ck  int64
}

func newTEMAParam(t *Ta, n1, n2, n3 int) *temaParam {
	p := &temaParam{
		n1:     n1,
		n2:     n2,
		n3:     n3,
		first:  newEMALeg(t, n1, SrcClose),
		second: emaParam{alpha: 2.0 / float64(n2+1), ck: -1},
		third:  emaParam{alpha: 2.0 / float64(n3+1), ck: -1},
		ck:     -1,
	}
	p.reset()
	return p
}

func (p *temaParam) reset() {
	p.first.reset()
	p.second.reset()
	p.third.reset()
	p.val = 0
	p.ck = -1
}

func (p *temaParam) bar(t *Ta, g int64) {
	p.second.next(p.first.val(), g)
	p.third.next(p.second.val, g)
	p.val = 3*p.first.val() - 3*p.second.val + p.third.val
}

func (p *temaParam) advance(t *Ta, upto int64) {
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

// TEMA 返回最新一根 K 线的三重指数移动平均。
//
// 对应 cinar 的 trend.Tema（默认 20 / 20 / 20）。典型用法 ta.TEMA(20, 20, 20)。
//
// 与 EMA / DEMA 的取舍：滞后 TEMA < DEMA < EMA，但噪声放大 TEMA > DEMA > EMA。
// 波动大的品种上 TEMA 容易在转折处"甩"出一个假尖，通常要配一个更慢的均线
// 做方向过滤。
//
// 复用 EMA(n1) 的共享状态（见 temaParam 的说明）。
// 窗口里的第一根就有值，头 n1+n2+n3 根处于暖机期。
func (t *Ta) TEMA(n1, n2, n3 int) (float64, error) {
	if n1 < 1 || n2 < 1 || n3 < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.temaParam(n1, n2, n3)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) temaParam(n1, n2, n3 int) *temaParam {
	for _, p := range t.temaParams {
		if p.n1 == n1 && p.n2 == n2 && p.n3 == n3 {
			return p
		}
	}
	p := newTEMAParam(t, n1, n2, n3)
	t.temaParams = append(t.temaParams, p)
	return p
}
