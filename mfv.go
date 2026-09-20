package main

// MFV 返回最新一根 K 线的资金流成交量（Money Flow Volume）。
//
//	MFV = MFM · Volume
//
// 对应 cinar 的 volume.Mfv。它是**逐根量**，不做累加 —— 累加发生在 AD 里，
// 窗口求和发生在 CMF 里。窗口滑动不会改变任何一根的历史取值。
//
// 没有参数、没有状态、没有暖机期。窗口为空时返回 errNoData。
func (t *Ta) MFV() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	k := t.Last()
	return mfmOf(k) * k.Volume, nil
}
