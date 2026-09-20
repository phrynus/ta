package main

import "fmt"

// OscillatorValue 是一根 K 线的"主线 / 信号线 / 柱"取值。
//
// 结构上与 MACDValue 相同，但用在按百分比定义振荡量的指标上（PPO / PVO），
// 单独一个类型是为了不让人把 PPO 的百分比值当成 MACD 的价格差值。
type OscillatorValue struct {
	Line   float64
	Signal float64
	Hist   float64
}

func (v OscillatorValue) String() string {
	return fmt.Sprintf("line: %.4f, signal: %.4f, hist: %.4f", v.Line, v.Signal, v.Hist)
}

// ppoParam 是一个具体 (短, 长, 信号) 组合的 PPO / PVO 运行状态。
//
//	Line   = 100 · (EMA_short(x) - EMA_long(x)) / EMA_long(x)
//	Signal = EMA_signal(Line)
//	Hist   = Line - Signal
//
// 对应 cinar 的 momentum.Ppo（收盘价，默认 12/26/9）与 momentum.Pvo（成交量，
// 同默认值）。两者除了源不同完全同构，所以共用一个参数结构，用 src 区分。
//
// 与 MACD 的差别：MACD 是两条 EMA 的**差**（价格量纲，不同标的不可比），
// PPO 是**相对差**（百分比，可跨标的比较）。
//
// 复用：短/长两条 EMA 各指向 t.emaParams 里对应 (周期, 源) 的共享实例，所以
// Ta.EMA(12) 与 PPO(12,26,9) 是同一条平滑；信号线的源是派生序列，永远是私有的。
//
// 状态是常数大小，与 K 线根数无关。
type ppoParam struct {
	short, long, signal int
	src                 string

	shortEma  emaLeg
	longEma   emaLeg
	signalEma emaParam

	val OscillatorValue
	ck  int64
}

func newPPOParam(t *Ta, short, long, signal int, src string) *ppoParam {
	p := &ppoParam{
		short:     short,
		long:      long,
		signal:    signal,
		src:       src,
		shortEma:  newEMALeg(t, short, src),
		longEma:   newEMALeg(t, long, src),
		signalEma: emaParam{alpha: 2.0 / float64(signal+1), ck: -1},
		ck:        -1,
	}
	p.reset()
	return p
}

func (p *ppoParam) reset() {
	p.shortEma.reset()
	p.longEma.reset()
	p.signalEma.reset()
	p.val = OscillatorValue{}
	p.ck = -1
}

func (p *ppoParam) bar(t *Ta, g int64) {
	s, l := p.shortEma.val(), p.longEma.val()
	line := 0.0
	if l != 0 {
		line = 100 * (s - l) / l
	}
	p.signalEma.next(line, g)
	p.val = OscillatorValue{Line: line, Signal: p.signalEma.val, Hist: line - p.signalEma.val}
}

func (p *ppoParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	p.shortEma.prepare(start)
	p.longEma.prepare(start)

	for g := start; g <= upto; g++ {
		x := t.bars[t.slot(g)].price(p.src)
		p.shortEma.drive(x, g)
		p.longEma.drive(x, g)
		p.bar(t, g)
	}
	p.ck = upto
}

// PPO 返回最新一根 K 线的百分比价格摆动三条线。
//
// 对应 cinar 的 momentum.Ppo（默认 12 / 26 / 9）。
// 典型用法 ta.PPO(12, 26, 9)。
//
// 与 MACD 的关系：PPO = MACD / EMA_long × 100，所以形态完全一样，但可以跨品种
// 比较（BTC 的 MACD 差值和 ETH 的没法比，PPO 可以）—— 做多品种策略时用 PPO
// 就能共用一套阈值。
//
// 复用 EMA(short, close) / EMA(long, close) 的共享状态。
// 三条线从第一根起就有值（EMA 拿源值起头），头 slow+signal 根处于暖机期。
func (t *Ta) PPO(short, long, signal int) (OscillatorValue, error) {
	return t.ppoLike(short, long, signal, SrcClose)
}

func (t *Ta) ppoLike(short, long, signal int, src string) (OscillatorValue, error) {
	if short < 1 || long < 1 || signal < 1 {
		return OscillatorValue{}, errBadParams
	}
	if t.count == 0 {
		return OscillatorValue{}, errNoData
	}

	p := t.ppoParam(short, long, signal, src)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) ppoParam(short, long, signal int, src string) *ppoParam {
	for _, p := range t.ppoParams {
		if p.short == short && p.long == long && p.signal == signal && p.src == src {
			return p
		}
	}
	p := newPPOParam(t, short, long, signal, src)
	t.ppoParams = append(t.ppoParams, p)
	return p
}
