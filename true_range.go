package main

// trueRangeOf 返回全局序号 g 这一根的真实波幅。
//
//	TR = max(High-Low, |High-prevClose|, |prevClose-Low|)
//
// 与 atrParam.bar 里那份逻辑相同，抽出来是为了让 CHOP 也能用同一份定义
// （CHOP 的分子就是 n 根 TR 的和）。
//
// g == t.base 时上一根已经移出窗口，拿不到前收，退化成 High-Low
// （与 TA-Lib 对首根的处理一致）。
func trueRangeOf(t *Ta, g int64) float64 {
	k := &t.bars[t.slot(g)]
	tr := k.High - k.Low
	if g > t.base {
		prevClose := t.bars[t.slot(g-1)].Close
		if d := k.High - prevClose; d > tr {
			tr = d
		}
		if d := prevClose - k.Low; d > tr {
			tr = d
		}
	}
	return tr
}

// TrueRange 返回最新一根 K 线的真实波幅。
//
// 对应 cinar 的 volatility.TrueRange（无参数）。
//
// 它是逐根量：没有参数、没有状态、没有暖机期，只取决于当前一根和它的前收。
// ATR 就是它的 Wilder 平滑，所以想要"平均波幅"用 ta.ATR(n)。
//
// 窗口为空时返回 errNoData。
func (t *Ta) TrueRange() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	return trueRangeOf(t, t.g), nil
}
