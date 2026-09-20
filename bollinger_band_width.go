package main

// BollingerBandWidth 返回最新一根 K 线的布林带宽度。
//
//	BW = (Upper - Lower) / Middle
//
// 对应 cinar 的 volatility.BollingerBandWidth。
//
// 两点与 cinar 一致、容易被忽略的地方：它是**比值不是百分比**（cinar 不乘 100），
// 并且中轨为 0 时返回 0。
//
// 它复用 BollingerBands 的状态，所以和 ta.BollingerBands(n, mult) 不会把同一个
// 窗口算两遍。
//
// 带宽常用来判断"挤压"（squeeze）：带宽缩到历史低位往往预示着一轮大波动，
// 但方向要靠别的指标定。
func (t *Ta) BollingerBandWidth(n int, mult float64) (float64, error) {
	bb, err := t.BollingerBands(n, mult)
	if err != nil {
		return 0, err
	}
	if bb.Middle == 0 {
		return 0, nil
	}
	return (bb.Upper - bb.Lower) / bb.Middle, nil
}
