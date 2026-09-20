package main

// trixParam 是一个具体周期 n 的 TRIX 运行状态。
//
//	EMA1 = EMA_n(Close)
//	EMA2 = EMA_n(EMA1)
//	EMA3 = EMA_n(EMA2)
//	TRIX = (EMA3_i - EMA3_{i-1}) / EMA3_{i-1}
//
// 对应 cinar 的 trend.Trix（默认 15）。
//
// 与 TA-Lib 的一处量纲差别：TA-Lib 的 TRIX **乘 100**，cinar 返回的是**比值**
// （0.02 表示 2%），本包照抄 cinar。想要百分比自己乘 100。
//
// 三重同周期 EMA 的意义：每次 EMA 都会滤掉一部分高频，三次之后几乎只剩
// 大级别趋势的"变化速度"。所以 TRIX 不看绝对水平（它恒在 0 附近），
// 只看穿越 0 轴与它的斜率。
//
// 复用：第一级 EMA(n, close) 指向 t.emaParams 里的共享实例。第二、三级私有。
//
// 状态是常数大小（约 190 B），与 K 线根数无关。
type trixParam struct {
	n int

	first  emaLeg
	second emaParam
	third  emaParam

	prev    float64
	hasPrev bool

	val float64
	ck  int64
}

func newTRIXParam(t *Ta, n int) *trixParam {
	p := &trixParam{
		n:      n,
		first:  newEMALeg(t, n, SrcClose),
		second: emaParam{alpha: 2.0 / float64(n+1), ck: -1},
		third:  emaParam{alpha: 2.0 / float64(n+1), ck: -1},
		ck:     -1,
	}
	p.reset()
	return p
}

func (p *trixParam) reset() {
	p.first.reset()
	p.second.reset()
	p.third.reset()
	p.prev = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *trixParam) bar(t *Ta, g int64) {
	p.second.next(p.first.val(), g)
	p.third.next(p.second.val, g)
	v := p.third.val

	if p.hasPrev && p.prev != 0 {
		p.val = (v - p.prev) / p.prev
	} else {
		p.val = 0
	}
	p.prev, p.hasPrev = v, true
	p.ck = g
}

func (p *trixParam) advance(t *Ta, upto int64) {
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

// TRIX 返回最新一根 K 线的三重指数平均变化率（**比值**，0.02 = 2%）。
//
// 对应 cinar 的 trend.Trix（默认 15）。典型用法 ta.TRIX(15)。
//
// 它是设计得很"钝"的指标：三重 EMA 之后噪声被压得很低，所以它的零轴穿越
// 是相当可靠的长期趋势确认；代价是转折要滞后很久，且不适合短线。
// 常见用法是"TRIX 上穿 0 且价格在均线之上"的双重确认。
//
// 复用 EMA(n) 的共享状态。窗口里的第一根就有值，头 3n 根处于暖机期。
func (t *Ta) TRIX(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.trixParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) trixParam(n int) *trixParam {
	for _, p := range t.trixParams {
		if p.n == n {
			return p
		}
	}
	p := newTRIXParam(t, n)
	t.trixParams = append(t.trixParams, p)
	return p
}
