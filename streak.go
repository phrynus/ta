package main

// streakParam 是 Streak（连续涨跌计数）的运行状态。
//
//	change = sign(Close_i - Close_{i-1})
//	change > 0 → streak = (上一步 > 0 ? 上一步 + 1 : 1)
//	change < 0 → streak = (上一步 < 0 ? 上一步 - 1 : -1)
//	change = 0 → streak = 0
//
// 对应 cinar 的 momentum.Streak（定义在 connors_rsi.go 里，没有独立文件）。
// 正值是连续上涨的根数、负值是连续下跌的根数。
//
// 状态是常数大小（约 32 B）。没有参数组合，整个 Ta 只有一份状态，直接内嵌
// （同 obv / ad / vpt）。
type streakParam struct {
	val       float64
	prevClose float64
	hasPrev   bool
	ck        int64
}

func (p *streakParam) reset() {
	p.val = 0
	p.prevClose = 0
	p.hasPrev = false
	p.ck = -1
}

func (p *streakParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		p.prevClose, p.hasPrev = k.Close, true
		p.ck = g
		return
	}
	switch {
	case k.Close > p.prevClose:
		if p.val > 0 {
			p.val++
		} else {
			p.val = 1
		}
	case k.Close < p.prevClose:
		if p.val < 0 {
			p.val--
		} else {
			p.val = -1
		}
	default:
		p.val = 0
	}
	p.prevClose = k.Close
	p.ck = g
}

func (p *streakParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// Streak 返回最新一根 K 线的连续涨跌计数（正 = 连涨根数，负 = 连跌根数）。
//
// 对应 cinar 的 momentum.Streak。它是 ConnorsRSI 的第二个分量，
// 单独用可以当"短期过热"的粗筛（例如连涨 5 根以上考虑减仓）。
//
// 没有参数、没有暖机期（窗口最早的一根记 0）。窗口为空时返回 errNoData。
func (t *Ta) Streak() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	if t.streak.ck < t.g {
		t.streak.advance(t, t.g)
	}
	return t.streak.val, nil
}
