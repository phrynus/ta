package main

import "math"

// Fv 返回现值 pv 在每期利率 rate 下经过 years 期之后的未来值。
//
//	FV = PV · (1 + rate)^years
//
// 对应 cinar 的 valuation.Fv(pv, rate, years)。
//
// 它不是时间序列指标：不吃 K 线、没有状态、没有暖机期，所以刻意**不做成
// Ta 的方法** —— 强行塞进 t.XXX(...) 的形状只会让人以为它依赖窗口里的行情。
// cinar 自己也是这么标的（该包 AGENTS.md 写着 "not streaming indicators"）。
//
// 单位约定（与 cinar 一致）：rate 是**每期利率的小数**（0.05 表示 5%，不是 5），
// years 是**整数期数**，不限于"年"（按调用方自己的周期口径解释）。
func Fv(pv, rate float64, years int) float64 {
	return pv * math.Pow(1+rate, float64(years))
}
