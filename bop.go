package main

// BOP 返回最新一根 K 线的均势指标（Balance of Power）。
//
//	BOP = (Close - Open) / (High - Low)
//
// 对应 cinar 的 trend.Bop（无参数）。它衡量"多头把价格从开盘推到收盘的能力"
// 占当根全幅的比例：+1 表示收在最高、开盘在最低（多头完胜），-1 反之。
//
// 没有参数、没有状态、没有暖机期：只取决于当前一根。High == Low 时返回 0
// （cinar 的兜底）。
//
// 与 Qstick 的分工：Qstick 对 (C-O) 做移动平均，BOP 先用 (H-L) 归一化再（可选地）
// 平滑 —— 所以 BOP 不会被大振幅的根主导，跨时段比较更稳。
//
// 窗口为空时返回 errNoData。
func (t *Ta) BOP() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	k := t.Last()
	if k.High <= k.Low {
		return 0, nil
	}
	return (k.Close - k.Open) / (k.High - k.Low), nil
}
