package main

// stochSeries 是"作用在任意派生序列上"的随机指标：%K 与它的 d 期 SMA 平滑。
//
// 它与 stochastic.go 里的 stochParam 是同公式的，差别只在**源值由调用方给出**，
// 而不是自己去 K 线上取收盘价 —— STC 要对 MACD 线（以及第一层随机的 %D）
// 再做两次随机，那两个序列都不在 K 线上。
//
// 一处刻意的处理：只有当极值窗口攒满之后才往 %D 的窗口里写值。否则暖机期
// 的 50（中性值）会混进 %D 的窗口和里，把第二个随机指标的输入污染掉 ——
// cinar 的流式实现天然没有这个问题（它的 %K 流在暖机期根本不发值），
// 这里必须显式对齐。
type stochSeries struct {
	n, d int

	hi winExt
	lo winExt
	kd winSum

	k  float64 // 当前 %K
	dv float64 // 当前 %D
}

func newStochSeries(n, d int) stochSeries {
	return stochSeries{n: n, d: d, hi: newWinExt(n), lo: newWinExt(n), kd: newWinSum(d)}
}

func (s *stochSeries) reset() {
	s.hi.reset()
	s.lo.reset()
	s.kd.reset()
	s.k = 0
	s.dv = 0
}

// ready 报告 %D 是否已经有效（极值窗口与平滑窗口都攒满）。
func (s *stochSeries) ready() bool { return s.kd.ready() }

// push 用序列的下一个值推进一根。
func (s *stochSeries) push(v float64, g int64) {
	s.hi.push(v, g)
	s.lo.push(v, g)

	if !s.hi.ready() {
		// 极值窗口没攒满：%K 记中性值 50，且不往 %D 的窗口里写。
		s.k, s.dv = 50, 0
		return
	}
	hi, _ := s.hi.max()
	lo, _ := s.lo.min()
	s.k = stochK(v, hi, lo, true)

	sum := s.kd.push(s.k, g)
	if s.kd.ready() {
		s.dv = sum / float64(s.d)
	} else {
		s.dv = 0
	}
}

// stcParam 是一个具体 (快, 慢, 随机周期, 平滑周期) 组合的 STC 运行状态。
//
//	MACD = EMA_fast(Close) - EMA_slow(Close)
//	%K1, %D1 = Stochastic_n(MACD)
//	%K2, %D2 = Stochastic_n(%D1)
//	STC = %D2
//
// 对应 cinar 的 trend.Stc（默认 23 / 50 / 10 / 3）。它把 MACD 的动量变化
// 再做两次随机归一化，所以输出是有界的 0–100，且对"动量拐点"非常敏感。
//
// 两处照抄 cinar 的细节：
//
//  1. 快慢腿用的是 **APO（两条 EMA 之差）**，不是带 signal 线的 MACD；
//  2. 两层随机的窗口都用同一个 n（KPeriod），平滑都用同一个 d（DPeriod），
//     且各自的平窗口极值相等时会输出 **50**（SafeDivide(..., 0.5) 兜底）。
//
// 复用：两条 EMA 指向 t.emaParams 的共享实例（同 APO 的做法）。
//
// 状态是常数大小 + 两个随机的窗口，与 K 线根数无关。
type stcParam struct {
	fast, slow, n, d int

	fastEma emaLeg
	slowEma emaLeg

	s1 stochSeries
	s2 stochSeries

	val float64
	ck  int64
}

func newSTCParam(t *Ta, fast, slow, n, d int) *stcParam {
	p := &stcParam{
		fast:    fast,
		slow:    slow,
		n:       n,
		d:       d,
		fastEma: newEMALeg(t, fast, SrcClose),
		slowEma: newEMALeg(t, slow, SrcClose),
		s1:      newStochSeries(n, d),
		s2:      newStochSeries(n, d),
		ck:      -1,
	}
	p.reset()
	return p
}

func (p *stcParam) reset() {
	p.fastEma.reset()
	p.slowEma.reset()
	p.s1.reset()
	p.s2.reset()
	p.val = 0
	p.ck = -1
}

func (p *stcParam) bar(t *Ta, g int64) {
	macd := p.fastEma.val() - p.slowEma.val()

	p.s1.push(macd, g)
	if !p.s1.ready() {
		// 第一层随机的 %D 还没就绪：不能把占位值喂给第二层。
		p.val = 0
		return
	}
	p.s2.push(p.s1.dv, g)
	if p.s2.ready() {
		p.val = p.s2.dv
	} else {
		p.val = 0
	}
}

func (p *stcParam) advance(t *Ta, upto int64) {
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

// STC 返回最新一根 K 线的 Schaff 趋势周期，取值 0–100。
//
// 对应 cinar 的 trend.Stc（默认 23 / 50 / 10 / 3）。
// 典型用法 ta.STC(23, 50, 10, 3)。
//
// 它的设计目的是"把 MACD 的滞后压掉"：MACD 在趋势转向时往往要等很久才穿零轴，
// 而 STC 通过两次随机归一化，直接把 MACD 的变化速度映射成 0–100，所以转向
// 提示早得多。常用阈值是 25 / 75。
//
// **一个容易误读成 bug 的语义**：在单边行情里 STC 会稳定输出 **50**。
// 原因是第二层随机的输入（第一层的 %D）被钉死在 0 或 100 上，窗口内最高等于
// 最低，于是命中"平窗口取 50"的兜底。这不是计算错误，cinar 的
// SafeDivide(..., 0.5)*100 也是同一行为 —— 但它意味着"强趋势里 STC 不再有
// 区分度"，不要拿 50 当成中性信号去用。
//
// 复用 EMA(fast) / EMA(slow) 的共享状态。
// 暖机期较长（约 fast + 2·(n+d) 根），窗口内不足时返回 0，不报错。
func (t *Ta) STC(fast, slow, n, d int) (float64, error) {
	if fast < 1 || slow < 1 || n < 1 || d < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.stcParam(fast, slow, n, d)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) stcParam(fast, slow, n, d int) *stcParam {
	for _, p := range t.stcParams {
		if p.fast == fast && p.slow == slow && p.n == n && p.d == d {
			return p
		}
	}
	p := newSTCParam(t, fast, slow, n, d)
	t.stcParams = append(t.stcParams, p)
	return p
}
