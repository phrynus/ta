package main

import "math"

// Npv 返回一串逐期现金流按每期折现率 rate 折现后的净现值。
//
//	NPV = Σ_{i=1..n} cfs[i-1] / (1 + rate)^i
//
// 对应 cinar 的 valuation.Npv(rate, cfs)。
//
// 注意**没有 t=0 的期初现金流**：cfs 的第一笔按第 1 期折现（指数是 1，不是 0）。
// 若要把期初投入算进去，自己减去，或者把那笔单独加在结果上。
//
// 参数顺序与 Fv/Pv 不同（rate 在前），这一点也照抄 cinar —— 同一个包里两套顺序
// 确实别扭，但保持一致比"改得顺手"更重要，避免两边对照时误用。
//
// 与 Fv/Pv 一样是纯函数，不是时间序列指标。cfs 为空时返回 0。
func Npv(rate float64, cfs []float64) float64 {
	var sum float64
	for i, cf := range cfs {
		sum += cf / math.Pow(1+rate, float64(i+1))
	}
	return sum
}
