package main

// ZScore 返回最新一根 K 线收盘价的 Z 分数。
//
//	Z = (Close - SMA_n(Close)) / Std_n(Close)     ← 总体标准差
//
// 对应 cinar 的 volatility.ZScore（默认 20）。用的是**均值**（SMA），
// 不是中位数；标准差是总体口径。
//
// 复用 SMA(n) 与 MovingStd(n) 的状态，与布林带族共享同一份窗口和与方差。
//
// 窗口内完全平盘（标准差为 0）时返回 0，不是 NaN。
func (t *Ta) ZScore(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	sm := t.smaParam(n, SrcClose)
	if sm.ck < t.g {
		sm.advance(t, t.g)
	}
	sd := t.stdevParam(n, SrcClose)
	if sd.ck < t.g {
		sd.advance(t, t.g)
	}
	if sd.val == 0 {
		return 0, nil
	}
	return (t.Last().Close - sm.val) / sd.val, nil
}
