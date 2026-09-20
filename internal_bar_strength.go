package main

// IBS 返回最新一根 K 线的内部强度（Internal Bar Strength），取值 0–1。
//
//	IBS = (Close - Low) / (High - Low)
//
// 对应 cinar 的 momentum.InternalBarStrength（文件名是 ibs.go）。
//
// 它衡量收盘收在当根区间的哪个位置：接近 1 说明收在最高（买盘强势），接近 0
// 说明收在最低。没有参数、没有状态、没有暖机期，直接读窗口里最新那根即可。
//
// 与 %B / %K 的分工：那些用的是多根窗口，IBS 只看当根 —— 所以它是所有
// "位置类"指标里最灵敏也最吵的一个，常被拿来做日内均值回归（例如 IBS < 0.2
// 买入、> 0.8 卖出），不适合单独做趋势判断。
//
// High == Low 时返回 0（cinar 的兜底）。窗口为空时返回 errNoData。
func (t *Ta) IBS() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	k := t.Last()
	if k.High <= k.Low {
		return 0, nil
	}
	return (k.Close - k.Low) / (k.High - k.Low), nil
}
