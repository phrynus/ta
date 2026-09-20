package main

// WeightedClose 返回最新一根 K 线的加权收盘价。
//
//	WC = (High + Low + 2·Close) / 4
//
// 对应 cinar 的 trend.WeightedClose（无参数）。它给收盘价双倍权重，所以比
// 典型价 (H+L+C)/3 更偏向收盘、比裸收盘价稍微平滑一点。
//
// 没有参数、没有状态、没有暖机期：只取决于当前一根。
// 窗口为空时返回 errNoData。
func (t *Ta) WeightedClose() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	k := t.Last()
	return (k.High + k.Low + 2*k.Close) / 4, nil
}
