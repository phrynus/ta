package main

// mfmOf 返回一根 K 线的资金流乘数（Money Flow Multiplier）。
//
//	MFM = ((C-L) - (H-C)) / (H-L) = (2C - H - L) / (H - L)
//
// 收盘在上半区为正（买压），下半区为负（卖压）；C=H 得 +1、C=L 得 -1、
// C=(H+L)/2 得 0。H == L（平盘）时是 0/0，这里取中性的 0 —— 与 cinar 的
// SafeDivide 兜底一致，并且让下游的 MFV / AD / CMF 自然地把这一根当作零贡献。
//
// 它是 MFM / MFV / AD / CMF 四个指标的公共底座，所以放在 MFM 这一份文件里，
// 由另外三个引用（同 trueRangeOf 被 ATR / CHOP 共用的做法）。
func mfmOf(k *Kline) float64 {
	if k.High <= k.Low {
		return 0
	}
	return (2*k.Close - k.High - k.Low) / (k.High - k.Low)
}

// MFM 返回最新一根 K 线的资金流乘数，取值 [-1, 1]。
//
// 对应 cinar 的 volume.Mfm。没有参数、没有状态、没有暖机期：只取决于当前一根，
// 直接读窗口里最新那根算出来即可。
//
// 窗口为空时返回 errNoData。
func (t *Ta) MFM() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	return mfmOf(t.Last()), nil
}
