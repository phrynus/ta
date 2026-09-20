package main

import "fmt"

// BandsValue 是一根 K 线的"上轨 / 中轨 / 下轨"取值。
//
// 布林带、Donchian 通道、Keltner 通道、Envelope、加速带都是这个形状，
// 所以共用同一个值类型 —— 按值返回，理由同 KDJValue。
type BandsValue struct {
	Upper  float64
	Middle float64
	Lower  float64
}

func (v BandsValue) String() string {
	return fmt.Sprintf("upper: %.4f, middle: %.4f, lower: %.4f", v.Upper, v.Middle, v.Lower)
}

// BollingerBands 返回最新一根 K 线的布林带三条线。
//
//	Middle = SMA_n(Close)
//	Std    = 总体标准差_n(Close)        ← 除以 n，不是 n-1
//	Upper  = Middle + mult·Std
//	Lower  = Middle - mult·Std
//
// 对应 cinar 的 volatility.BollingerBands（默认 Period=20、Multiplier=2）。
// 中轨是 **SMA**（不是 EMA），与 cinar 一致。
//
// 复用：中轨直接用 SMA(n, close) 的状态、标准差直接用 MovingStd(n, close)
// 的状态，所以
//
//	bb, _ := ta.BollingerBands(20, 2)
//	sd, _ := ta.MovingStd(20)
//	sm, _ := ta.SMA(20)
//
// 三者共用同一份窗口和与方差，同一条序列不跑第二遍。
//
// mult 不进状态键 —— 换倍数只会改上下轨，中轨与标准差不变，所以
// BollingerBands(20, 2) 与 BollingerBands(20, 2.5) 共用同一份窗口状态。
//
// 窗口内不足 n 根时中轨与标准差都记 0（三条线都是 0），不报错。
func (t *Ta) BollingerBands(n int, mult float64) (BandsValue, error) {
	if n < 1 {
		return BandsValue{}, errBadParams
	}
	if t.count == 0 {
		return BandsValue{}, errNoData
	}

	sm := t.smaParam(n, SrcClose)
	if sm.ck < t.g {
		sm.advance(t, t.g)
	}
	sd := t.stdevParam(n, SrcClose)
	if sd.ck < t.g {
		sd.advance(t, t.g)
	}

	mid := sm.val
	band := mult * sd.val
	return BandsValue{Upper: mid + band, Middle: mid, Lower: mid - band}, nil
}
