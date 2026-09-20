package main

import "math"

// AnnualizedHistoricalVolatility 返回最新一根 K 线的年化历史波动率。
//
//	AHV = HV · sqrt(tradingDays)
//
// 对应 cinar 的 volatility.AnnualizedHistoricalVolatility（默认周期 21、
// 年化天数 252，结果约等于 HV × 15.87）。同样**不乘 100**。
//
// 复用：直接读 HistoricalVolatility(n) 的那份状态再乘年化因子，所以
//
//	hv, _ := ta.HistoricalVolatility(21)
//	ahv, _ := ta.AnnualizedHistoricalVolatility(21, 252)
//
// 不会把收益率序列建两遍，也没有多占任何状态 —— 这也是它没有自己的
// param 结构、只有这个函数的原因。
//
// tradingDays 要按标的的实际交易日填：加密 7×24 市场用 365，A 股约 244，
// 美股约 252。填错了年化倍数就会系统性偏大或偏小。
func (t *Ta) AnnualizedHistoricalVolatility(n int, tradingDays float64) (float64, error) {
	if n < 1 || !(tradingDays > 0) {
		return 0, errBadParams
	}
	hv, err := t.HistoricalVolatility(n)
	if err != nil {
		return 0, err
	}
	return hv * math.Sqrt(tradingDays), nil
}
