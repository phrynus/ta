package main

// TypicalPrice 返回最新一根 K 线的典型价格。
//
//	TP = (High + Low + Close) / 3
//
// 对应 cinar 的 trend.TypicalPrice（无参数）。它是收盘价的一个更"抗影线"的
// 替代品：把当根区间中点也纳入，所以不会因为一根长影线而完全失真。
//
// 没有参数、没有状态、没有暖机期。CCI 与 MFI 内部用的就是它。
// 窗口为空时返回 errNoData。
func (t *Ta) TypicalPrice() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	k := t.Last()
	return (k.High + k.Low + k.Close) / 3, nil
}
