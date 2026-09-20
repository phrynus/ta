package main

import "fmt"

// ElderRayValue 是一根 K 线的 Elder 多空力度取值。
//
// 两者都是相对同一条 EMA 的**距离**，所以可以直接和 ATR 比大小来判断力度
// （例如 Bull > 0.5·ATR 才算"有力度"）。
type ElderRayValue struct {
	Bull float64 // High - EMA_n(Close)
	Bear float64 // Low  - EMA_n(Close)
}

func (v ElderRayValue) String() string {
	return fmt.Sprintf("bull: %.4f, bear: %.4f", v.Bull, v.Bear)
}

// elderParam 是一个具体周期 n 的 Elder 多空力度运行状态。
//
//	Bull = High - EMA_n(Close)
//	Bear = Low  - EMA_n(Close)
//
// 对应 cinar 的 momentum.ElderRay（默认 13）。
//
// 复用：EMA(n, close) 直接指向 t.emaParams 里那个共享实例（同 KeltnerChannel
// 的做法），所以 Ta.EMA(13) 与 ElderRay(13) 是同一条平滑。共享状态跑过头时
// 才回退到私有副本（见 legs.go）。
//
// 状态是常数大小，与 K 线根数无关。
type elderParam struct {
	n   int
	ema emaLeg

	val ElderRayValue
	ck  int64
}

func newElderParam(t *Ta, n int) *elderParam {
	p := &elderParam{n: n, ema: newEMALeg(t, n, SrcClose), ck: -1}
	p.reset()
	return p
}

func (p *elderParam) reset() {
	p.ema.reset()
	p.val = ElderRayValue{}
	p.ck = -1
}

func (p *elderParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	mid := p.ema.val()
	p.val = ElderRayValue{Bull: k.High - mid, Bear: k.Low - mid}
}

func (p *elderParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	p.ema.prepare(start)
	for g := start; g <= upto; g++ {
		p.ema.drive(t.bars[t.slot(g)].Close, g)
		p.bar(t, g)
	}
	p.ck = upto
}

// ElderRay 返回最新一根 K 线的 Elder 多空力度。
//
// 对应 cinar 的 momentum.ElderRay（默认 13）。典型用法 ta.ElderRay(13)。
//
// 用法上 Bull 与 Bear 要连起来看：Bull > 0 说明最高价在均线之上（多头有能力把
// 价格推上去），Bear < 0 说明最低价在均线之下。Elder 本人的规则是"Bear 在下跌
// 趋势里回升到 0 附近 + Bull 转正"才算买点，单看一边容易被影线骗。
//
// 复用 EMA(n) 的共享状态。窗口内不足 n 根时是部分窗口的 EMA，不报错。
func (t *Ta) ElderRay(n int) (ElderRayValue, error) {
	if n < 1 {
		return ElderRayValue{}, errBadParams
	}
	if t.count == 0 {
		return ElderRayValue{}, errNoData
	}

	p := t.elderParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) elderParam(n int) *elderParam {
	for _, p := range t.elderParams {
		if p.n == n {
			return p
		}
	}
	p := newElderParam(t, n)
	t.elderParams = append(t.elderParams, p)
	return p
}
