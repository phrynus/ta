package main

import "fmt"

// KVOValue 是一根 K 线的 KVO 取值。
//
// 按值返回，理由同 KDJValue：指针版本每次调用都要堆分配一个对象并装箱。
type KVOValue struct {
	KVO    float64 // 短期 EMA(VF) - 长期 EMA(VF)
	Signal float64 // KVO 线的 signalPeriod 周期 EMA
}

func (v KVOValue) String() string {
	return fmt.Sprintf("kvo: %.4f, signal: %.4f", v.KVO, v.Signal)
}

// kvoParam 是一个具体 (短, 长, 信号) 组合的 KVO 运行状态。
//
// KVO（Klinger Volume Oscillator，克林格成交量摆动）先把成交量按"典型价格
// 方向"打上符号，再做两条 EMA 相减：
//
//	trend_i = +1  若 High_i > High_{i-1} 且 Low_i >= Low_{i-1}
//	          -1  若 High_i <= High_{i-1} 且 Low_i < Low_{i-1}
//	           0  其余（混合情形，等价于这一根的成交量不参与）
//	VF_i    = Volume_i · trend_i
//	KVO     = EMA_short(VF) - EMA_long(VF)
//	Signal  = EMA_signal(KVO)
//
// 三条 EMA 都是普通 EMA（第一个值直接取源值），与 Ta.EMA 同一套语义。
//
// 与 cinar 的一处**刻意的差异**：cinar 的两条 EMA 各自从不同的暖机点开始输出，
// 所以要额外把短边跳过 (长-短) 根来对齐；本包是逐根驱动的，两条 EMA 在每一根
// 上都有值、天然对齐，不需要这个位移。代价是暖机期的数值与 cinar 不完全相同
// （cinar 在暖机期不输出，本包输出但不可用），收敛之后一致。
//
// 状态是常数大小（约 250 B），与 K 线根数无关。
type kvoParam struct {
	short, long, signal int

	emaShort  emaParam
	emaLong   emaParam
	emaSignal emaParam

	prevHigh, prevLow float64
	hasPrev           bool

	val KVOValue
	ck  int64
}

func newKVOParam(short, long, signal int) *kvoParam {
	return &kvoParam{
		short:     short,
		long:      long,
		signal:    signal,
		emaShort:  emaParam{alpha: 2.0 / float64(short+1), ck: -1},
		emaLong:   emaParam{alpha: 2.0 / float64(long+1), ck: -1},
		emaSignal: emaParam{alpha: 2.0 / float64(signal+1), ck: -1},
		ck:        -1,
	}
}

func (p *kvoParam) reset() {
	p.emaShort.reset()
	p.emaLong.reset()
	p.emaSignal.reset()
	p.prevHigh, p.prevLow = 0, 0
	p.hasPrev = false
	p.val = KVOValue{}
	p.ck = -1
}

func (p *kvoParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		// 窗口最早的一根拿不到前一根的高低价，方向无从判断：跳过这一根，
		// 于是 VF 序列从第 2 根开始（与 cinar 把首项 Skip 掉一致）。
		p.prevHigh, p.prevLow, p.hasPrev = k.High, k.Low, true
		p.ck = g
		return
	}

	trend := 0.0
	switch {
	case k.High > p.prevHigh && k.Low >= p.prevLow:
		trend = 1
	case k.High <= p.prevHigh && k.Low < p.prevLow:
		trend = -1
	}
	p.prevHigh, p.prevLow = k.High, k.Low

	vf := k.Volume * trend
	p.emaShort.next(vf, g)
	p.emaLong.next(vf, g)

	kvo := p.emaShort.val - p.emaLong.val
	p.emaSignal.next(kvo, g)
	p.val = KVOValue{KVO: kvo, Signal: p.emaSignal.val}
	p.ck = g
}

func (p *kvoParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// KVO 返回最新一根 K 线的克林格成交量摆动与它的信号线。
//
// 对应 cinar 的 volume.Kvo（默认 34 / 55 / 13，且 cinar 只提供无参构造）。
// 典型用法 ta.KVO(34, 55, 13)。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。
//
// 暖机期：三条 EMA 从第一根起就有值，所以头几十根处于暖机期、数值没有参考意义；
// 至少要等 long + signal 根以后再用（cinar 的 IdlePeriod 是 long-1 + signal-1 + 1）。
func (t *Ta) KVO(short, long, signal int) (KVOValue, error) {
	if short < 1 || long < 1 || signal < 1 {
		return KVOValue{}, errBadParams
	}
	if t.count == 0 {
		return KVOValue{}, errNoData
	}

	p := t.kvoParam(short, long, signal)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) kvoParam(short, long, signal int) *kvoParam {
	for _, p := range t.kvoParams {
		if p.short == short && p.long == long && p.signal == signal {
			return p
		}
	}
	p := newKVOParam(short, long, signal)
	t.kvoParams = append(t.kvoParams, p)
	return p
}
