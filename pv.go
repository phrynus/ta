package main

import "math"

// Pv 返回未来值 fv 按每期利率 rate 折现 years 期之后的现值。
//
//	PV = FV / (1 + rate)^years
//
// 恒为 Fv 的逆运算，对应 cinar 的 valuation.Pv(fv, rate, years)。
//
// 与 Fv 一样，它不是时间序列指标（不吃 K 线、没有状态），所以是普通纯函数
// 而不是 Ta 的方法。rate 是每期利率的小数，years 是整数期数。
func Pv(fv, rate float64, years int) float64 {
	return fv / math.Pow(1+rate, float64(years))
}
