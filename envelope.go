package main

// Envelope 返回最新一根 K 线的均线包络线三条线（SMA 版本）。
//
//	Middle = SMA_n(Close)
//	Upper  = Middle · (1 + pct/100)
//	Lower  = Middle · (1 - pct/100)
//
// 对应 cinar 的 trend.Envelope 用 SMA 构造的那一支
// （NewEnvelopeWithSma，默认 Period=20、Percentage=20）。
//
// 注意 pct 是**百分数**：20 表示 ±20%（不是 0.2）。
//
// 与布林带的分工：包络线的宽度是固定的百分比，所以它衡量的是"价格离均线多远"
// 的绝对尺度；布林带的宽度随波动自适应。震荡市里包络线更可靠，趋势市里
// 布林带更不容易被反复击穿。
//
// 复用 SMA(n) 的共享状态。窗口内不足 n 根时三条线都是部分窗口的结果，不报错。
func (t *Ta) Envelope(n int, pct float64) (BandsValue, error) {
	if n < 1 {
		return BandsValue{}, errBadParams
	}
	if t.count == 0 {
		return BandsValue{}, errNoData
	}

	sm := t.smaParam(n, SrcClose)
	if sm.ck < t.g {
		sm.advance(t, t.g)
	}
	mid := sm.val
	return BandsValue{
		Upper:  mid * (1 + pct/100),
		Middle: mid,
		Lower:  mid * (1 - pct/100),
	}, nil
}

// EnvelopeEMA 返回最新一根 K 线的均线包络线三条线（EMA 版本）。
//
// 与 Envelope 唯一的差别是中轨用 EMA 而不是 SMA，对应 cinar 的
// NewEnvelopeWithEma（默认同样是 Period=20、Percentage=20）。
//
// EMA 版更贴价、拐点更早；SMA 版更平滑、更少被单根大波动带偏。
//
// 复用 EMA(n) 的共享状态。
func (t *Ta) EnvelopeEMA(n int, pct float64) (BandsValue, error) {
	if n < 1 {
		return BandsValue{}, errBadParams
	}
	if t.count == 0 {
		return BandsValue{}, errNoData
	}

	em := t.emaCalc(n, SrcClose)
	if em.ck < t.g {
		em.advance(t, t.g)
	}
	mid := em.val
	return BandsValue{
		Upper:  mid * (1 + pct/100),
		Middle: mid,
		Lower:  mid * (1 - pct/100),
	}, nil
}
