package main

import "fmt"

// IchimokuValue 是一根 K 线的云图取值。
//
// **位移语义（重要）**：Ichimoku 的五条线在图上都有位移，而位移需要"未来数据"。
// 本包的取舍是让每一条都取**当前这一根上能看到的值**：
//
//	Conversion / Base —— 当前一根算出的转换线 / 基准线（无位移）
//	SpanA / SpanB     —— **画在当前一根上的**云带，也就是 lagging 根之前算出的值
//	                     （用 ring 存下来回读，所以可以直接和 Close 比大小）
//	Lagging           —— 当前这一根的收盘价（它会被画到 lagging 根之前）
//
// 这样"价格在云上/云下"这类判断可以直接用 SpanA/SpanB 和 Close 比较，
// 不需要调用方自己再去做位移对齐 —— 对实盘判断来说这是最有用的口径。
type IchimokuValue struct {
	Conversion float64
	Base       float64
	SpanA      float64
	SpanB      float64
	Lagging    float64
}

func (v IchimokuValue) String() string {
	return fmt.Sprintf("tenkan: %.4f, kijun: %.4f, spanA: %.4f, spanB: %.4f, chikou: %.4f",
		v.Conversion, v.Base, v.SpanA, v.SpanB, v.Lagging)
}

// ichimokuParam 是一个具体 (转换, 基准, 领先, 滞后) 组合的云图运行状态。
//
//	Tenkan  = (max_conv(High) + min_conv(Low)) / 2
//	Kijun   = (max_base(High) + min_base(Low)) / 2
//	SenkouA = (Tenkan + Kijun) / 2
//	SenkouB = (max_span(High) + min_span(Low)) / 2
//	Chikou  = Close
//
// 对应 cinar 的 momentum.IchimokuCloud（默认 9 / 26 / 52 / 26）。
//
// 状态是 O(conv + base + span + lagging)：六个 winExt（转换/基准/领先各自一对
// 高低窗口）加两个 lagging+1 槽的 winRing（存云带的两个值，用于位移回读）。
// 默认参数下约 3 KB，是本包状态最大的单个指标 —— 这是云图本身的性质，
// 与 K 线根数无关。
type ichimokuParam struct {
	conv, base, span, lagging int

	convHi, convLo winExt
	baseHi, baseLo winExt
	spanHi, spanLo winExt

	spanARing winRing
	spanBRing winRing

	val IchimokuValue
	ck  int64
}

func newIchimokuParam(conv, base, span, lagging int) *ichimokuParam {
	return &ichimokuParam{
		conv:      conv,
		base:      base,
		span:      span,
		lagging:   lagging,
		convHi:    newWinExt(conv),
		convLo:    newWinExt(conv),
		baseHi:    newWinExt(base),
		baseLo:    newWinExt(base),
		spanHi:    newWinExt(span),
		spanLo:    newWinExt(span),
		spanARing: newWinRing(lagging + 1),
		spanBRing: newWinRing(lagging + 1),
		ck:        -1,
	}
}

func (p *ichimokuParam) reset() {
	p.convHi.reset()
	p.convLo.reset()
	p.baseHi.reset()
	p.baseLo.reset()
	p.spanHi.reset()
	p.spanLo.reset()
	p.spanARing.reset()
	p.spanBRing.reset()
	p.val = IchimokuValue{}
	p.ck = -1
}

func (p *ichimokuParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	p.convHi.push(k.High, g)
	p.convLo.push(k.Low, g)
	p.baseHi.push(k.High, g)
	p.baseLo.push(k.Low, g)
	p.spanHi.push(k.High, g)
	p.spanLo.push(k.Low, g)

	conv := midOf(p.convHi, p.convLo)
	base := midOf(p.baseHi, p.baseLo)
	spanA := (conv + base) / 2
	spanB := midOf(p.spanHi, p.spanLo)

	// 云带：把当前算出的值写进环，回读 lagging 根之前的那个 —— 那才是画在
	// 当前一根上的云。环没攒满（暖机期）时记 0。
	p.spanARing.push(spanA, g)
	p.spanBRing.push(spanB, g)
	plottedA, plottedB := 0.0, 0.0
	if p.spanARing.ready() {
		plottedA = p.spanARing.at(g, p.lagging)
		plottedB = p.spanBRing.at(g, p.lagging)
	}

	p.val = IchimokuValue{
		Conversion: conv,
		Base:       base,
		SpanA:      plottedA,
		SpanB:      plottedB,
		Lagging:    k.Close,
	}
	p.ck = g
}

// midOf 返回一对高低窗口的 (最高 + 最低) / 2；窗口没满时返回 0。
func midOf(hi, lo winExt) float64 {
	h, okHi := hi.max()
	l, okLo := lo.min()
	if !okHi || !okLo {
		return 0
	}
	return (h + l) / 2
}

func (p *ichimokuParam) advance(t *Ta, upto int64) {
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

// IchimokuCloud 返回最新一根 K 线的云图五条线。
//
// 对应 cinar 的 momentum.IchimokuCloud（默认 9 / 26 / 52 / 26）。
// 典型用法 ta.IchimokuCloud(9, 26, 52, 26)。
//
// 位移语义见 IchimokuValue 的说明：SpanA/SpanB 是**画在当前一根上的云带**
// （由 lagging 根之前的计算得到），所以可以直接和 Close 比大小。
//
// 常见读法：价格在云上 + 转换线在基准线之上 = 多头；云带越厚说明支撑/阻力越远。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 每根做六次 O(n) 极值扫描，全程零分配。
// 窗口内不足 span 根时各条线不完整（未攒满的记 0），不报错。
func (t *Ta) IchimokuCloud(conv, base, span, lagging int) (IchimokuValue, error) {
	if conv < 1 || base < 1 || span < 1 || lagging < 0 {
		return IchimokuValue{}, errBadParams
	}
	if t.count == 0 {
		return IchimokuValue{}, errNoData
	}

	p := t.ichimokuParam(conv, base, span, lagging)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) ichimokuParam(conv, base, span, lagging int) *ichimokuParam {
	for _, p := range t.ichimokuParams {
		if p.conv == conv && p.base == base && p.span == span && p.lagging == lagging {
			return p
		}
	}
	p := newIchimokuParam(conv, base, span, lagging)
	t.ichimokuParams = append(t.ichimokuParams, p)
	return p
}
