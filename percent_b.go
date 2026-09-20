package main

// PercentB 返回最新一根 K 线的 %B（收盘价在布林带里的相对位置）。
//
//	%B = (Close - Lower) / (Upper - Lower)
//
// 0 表示贴下轨、1 表示贴上轨、0.5 表示中轨。对应 cinar 的
// volatility.PercentB（默认 Period=20、Multiplier=2）。
//
// 带宽为 0（窗口内完全平盘）时返回 **0.5** 中性值，不是 NaN ——
// 与 cinar 的 SafeDivide 兜底一致。
//
// 与 ZScore 的分工：两者都在衡量"价格离中轨多远"，%B 用带宽归一化（有界 0–1），
// ZScore 用标准差归一化（无界）。做阈值判断用 %B 更直观。
func (t *Ta) PercentB(n int, mult float64) (float64, error) {
	bb, err := t.BollingerBands(n, mult)
	if err != nil {
		return 0, err
	}
	width := bb.Upper - bb.Lower
	if width == 0 {
		return 0.5, nil
	}
	return (t.Last().Close - bb.Lower) / width, nil
}
