package main

import "fmt"

// ChaikinValue 是一根 K 线的蔡金摆动取值。
type ChaikinValue struct {
	Oscillator float64 // EMA_short(AD) - EMA_long(AD)
	AD         float64 // 同期的累积/派发线
}

func (v ChaikinValue) String() string {
	return fmt.Sprintf("osc: %.4f, ad: %.4f", v.Oscillator, v.AD)
}

// chaikinParam 是一个具体 (短, 长) 组合的蔡金摆动运行状态。
//
//	CO = EMA_short(AD) - EMA_long(AD)
//
// 对应 cinar 的 momentum.ChaikinOscillator（默认 3 / 10）。它是对 AD（累积/
// 派发线）做两条 EMA 相减，所以本质是"资金流的动量"，零轴穿越代表资金流转向。
//
// AD 是累计量，本包已经有 Ta.AD() 的共享状态（t.ad），这里直接复用它逐根取增量，
// 而不是再维护一份 AD —— 于是 AD() 与 ChaikinOscillator() 读到的是同一条线。
//
// 状态是常数大小（两条 EMA 加配置），与 K 线根数无关。
type chaikinParam struct {
	short, long int

	shortEma emaParam
	longEma  emaParam

	val ChaikinValue
	ck  int64
}

func newChaikinParam(short, long int) *chaikinParam {
	return &chaikinParam{
		short:    short,
		long:     long,
		shortEma: emaParam{alpha: 2.0 / float64(short+1), ck: -1},
		longEma:  emaParam{alpha: 2.0 / float64(long+1), ck: -1},
		ck:       -1,
	}
}

func (p *chaikinParam) reset() {
	p.shortEma.reset()
	p.longEma.reset()
	p.val = ChaikinValue{}
	p.ck = -1
}

func (p *chaikinParam) bar(t *Ta, g int64) {
	// AD 的状态由 Ta.AD 驱动；这里把它推到本根再取增量。
	if t.ad.ck < g {
		t.ad.advance(t, g)
	}
	ad := t.ad.val

	p.shortEma.next(ad, g)
	p.longEma.next(ad, g)
	p.val = ChaikinValue{Oscillator: p.shortEma.val - p.longEma.val, AD: ad}
	p.ck = g
}

func (p *chaikinParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// ChaikinOscillator 返回最新一根 K 线的蔡金摆动与同期的 AD 线。
//
// 对应 cinar 的 momentum.ChaikinOscillator（默认 3 / 10）。
// 典型用法 ta.ChaikinOscillator(3, 10)。
//
// 返回值里同时给出 AD 本身，是因为两者要连起来看：AD 创新高而摆动没跟上，
// 说明资金流的加速度在衰减。
//
// 复用：内部直接用 Ta.AD() 的那份累计状态，不会把 AD 算两遍。
//
// 窗口里的第一根就有值（AD 没有暖机期，EMA 拿第一个值起头），所以头几十根
// 处于暖机期、数值没有参考意义。
func (t *Ta) ChaikinOscillator(short, long int) (ChaikinValue, error) {
	if short < 1 || long < 1 {
		return ChaikinValue{}, errBadParams
	}
	if t.count == 0 {
		return ChaikinValue{}, errNoData
	}

	p := t.chaikinParam(short, long)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) chaikinParam(short, long int) *chaikinParam {
	for _, p := range t.chaikinParams {
		if p.short == short && p.long == long {
			return p
		}
	}
	p := newChaikinParam(short, long)
	t.chaikinParams = append(t.chaikinParams, p)
	return p
}
