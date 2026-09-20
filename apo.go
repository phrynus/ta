package main

// apoParam 是一个具体 (快, 慢) 组合的绝对价格摆动运行状态。
//
// APO（Absolute Price Oscillator）就是两条 EMA 的差：
//
//	APO = EMA_fast(Close) - EMA_slow(Close)
//
// 对应 cinar 的 trend.Apo（默认 **14 / 30**，不是 MACD 那套 12/26）。
//
// 与 MACD 的差别：APO 只有一条线，没有 signal 与柱，所以它等价于 MACD 的
// MACD 线（快慢线之差）；反过来说 ta.MACD 的 MACD 字段与同参数的 APO 相等。
//
// 复用：两条 EMA 各指向 t.emaParams 里对应周期的共享实例，所以 Ta.EMA(fast)
// 与 APO(fast, slow) 是同一条平滑，不会算两遍。
//
// 状态是常数大小（两条腿 + 配置），与 K 线根数无关。
type apoParam struct {
	fast, slow int

	fastEma emaLeg
	slowEma emaLeg

	val float64
	ck  int64
}

func newAPOParam(t *Ta, fast, slow int) *apoParam {
	p := &apoParam{
		fast:    fast,
		slow:    slow,
		fastEma: newEMALeg(t, fast, SrcClose),
		slowEma: newEMALeg(t, slow, SrcClose),
		ck:      -1,
	}
	p.reset()
	return p
}

func (p *apoParam) reset() {
	p.fastEma.reset()
	p.slowEma.reset()
	p.val = 0
	p.ck = -1
}

func (p *apoParam) bar(t *Ta, g int64) {
	p.val = p.fastEma.val() - p.slowEma.val()
}

func (p *apoParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	p.fastEma.prepare(start)
	p.slowEma.prepare(start)

	for g := start; g <= upto; g++ {
		x := t.bars[t.slot(g)].Close
		p.fastEma.drive(x, g)
		p.slowEma.drive(x, g)
		p.bar(t, g)
	}
	p.ck = upto
}

// APO 返回最新一根 K 线的绝对价格摆动。
//
// 对应 cinar 的 trend.Apo（默认 14 / 30）。典型用法 ta.APO(14, 30)。
//
// 零轴穿越是趋势转向；与 MACD 一样，它也可以看背离。因为省掉了 signal 线，
// 它比 MACD 更直接，但也少了"柱"这个二次确认。
//
// 复用 EMA(fast) / EMA(slow) 的共享状态。
// 窗口内不足 slow 根时是部分窗口的结果，头 slow 根处于暖机期、没有参考意义。
func (t *Ta) APO(fast, slow int) (float64, error) {
	if fast < 1 || slow < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.apoParam(fast, slow)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) apoParam(fast, slow int) *apoParam {
	for _, p := range t.apoParams {
		if p.fast == fast && p.slow == slow {
			return p
		}
	}
	p := newAPOParam(t, fast, slow)
	t.apoParams = append(t.apoParams, p)
	return p
}
