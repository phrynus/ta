package main

// PVO 返回最新一根 K 线的百分比成交量摆动三条线。
//
//	Line   = 100 · (EMA_short(Volume) - EMA_long(Volume)) / EMA_long(Volume)
//	Signal = EMA_signal(Line)
//	Hist   = Line - Signal
//
// 对应 cinar 的 momentum.Pvo（默认 12 / 26 / 9）。公式与 PPO 完全一致，
// 只是源换成**成交量**。
//
// 它衡量的是"成交量自身的动量"：放量上涨 vs 缩量上涨的区别，常常比价格指标
// 更早给出转折提示。零轴穿越表示成交量重心在往长均线之上/之下移动。
//
// 复用 EMA(short, volume) / EMA(long, volume) 的共享状态 ——
// Ta.EMA(12, SrcVolume) 与 PVO(12,26,9) 是同一条平滑，不会算两遍。
//
// 参数结构与推进逻辑都在 ppo.go 里（两者同构），这里只是换源转发。
func (t *Ta) PVO(short, long, signal int) (OscillatorValue, error) {
	return t.ppoLike(short, long, signal, SrcVolume)
}
