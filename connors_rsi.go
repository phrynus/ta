package main

// wilderRSI 是对**任意派生序列**做 Wilder 平滑 RSI 的状态。
//
// 与 rsiParam 同公式（前 n 个 delta 取简单平均作初值，之后按 (n-1)/n 递推），
// 区别只在源值由调用方逐根给出，而不是自己去 K 线上取价 —— ConnorsRSI 的
// 第二个分量要对 Streak（连续涨跌计数）序列求 RSI，那个序列不在 K 线上。
//
// 状态是常数大小（约 64 B），与 K 线根数无关。
//
// 全平盘（avgGain 与 avgLoss 都为 0）时取中性值 50，与 rsiParam 一致。
type wilderRSI struct {
	n int

	avgGain, avgLoss float64
	sumGain, sumLoss float64
	seen             int
	init             bool

	prev    float64
	hasPrev bool

	val float64
}

func (w *wilderRSI) reset() {
	w.avgGain, w.avgLoss = 0, 0
	w.sumGain, w.sumLoss = 0, 0
	w.seen = 0
	w.init = false
	w.prev = 0
	w.hasPrev = false
	w.val = 0
}

// next 用序列的下一个值推进一格。
func (w *wilderRSI) next(v float64) {
	if !w.hasPrev {
		w.prev, w.hasPrev = v, true
		return
	}
	delta := v - w.prev
	w.prev = v

	gain, loss := delta, 0.0
	if delta <= 0 {
		gain, loss = 0, -delta
	}

	if w.init {
		w.avgGain = (float64(w.n-1)*w.avgGain + gain) / float64(w.n)
		w.avgLoss = (float64(w.n-1)*w.avgLoss + loss) / float64(w.n)
	} else {
		w.sumGain += gain
		w.sumLoss += loss
		w.seen++
		if w.seen < w.n {
			return
		}
		w.avgGain = w.sumGain / float64(w.seen)
		w.avgLoss = w.sumLoss / float64(w.seen)
		w.init = true
	}

	if total := w.avgGain + w.avgLoss; total > 0 {
		w.val = 100 * w.avgGain / total
	} else {
		w.val = 50
	}
}

// crsiParam 是一个具体 (RSI 周期, Streak-RSI 周期, 百分位周期) 组合的 ConnorsRSI 状态。
//
//	CRSI = ( RSI_p(Close) + RSI_s(Streak(Close)) + PercentRank_n(ROC(1)) ) / 3
//
// 对应 cinar 的 momentum.ConnorsRsi（默认 3 / 2 / 100）。三个分量衡量三种不同
// 的"短期超买超卖"：价格涨跌的强度、连续同向的根数、当前涨幅在历史上的分位。
// 取平均后比单用 RSI 少很多假信号（代价是信号更少）。
//
// 三个分量的暖机期差别很大（百分位那一路要 100 根），所以 ConnorsRSI 的暖机由
// 最长的一路决定：约 100 根之后才可用。
//
// 状态是 O(n + s)：Streak 的 RSI 用一份 wilderRSI，百分位用一份 rankPeriod 槽的
// winRing 存 ROC(1)（n=100 时 800 B），加收盘价的 RSI 状态与前收。
type crsiParam struct {
	rsiPeriod, streakRsiPeriod, rankPeriod int

	rsi       rsiParam
	streak    float64
	streakRSI wilderRSI

	rocRing winRing

	prevClose float64
	hasPrev   bool

	val float64
	ck  int64
}

func newCRSIParam(rsiPeriod, streakRsiPeriod, rankPeriod int) *crsiParam {
	return &crsiParam{
		rsiPeriod:       rsiPeriod,
		streakRsiPeriod: streakRsiPeriod,
		rankPeriod:      rankPeriod,
		rsi:             rsiParam{n: rsiPeriod, src: SrcClose, ck: -1},
		streakRSI:       wilderRSI{n: streakRsiPeriod},
		rocRing:         newWinRing(rankPeriod),
		ck:              -1,
	}
}

func (p *crsiParam) reset() {
	p.rsi.reset()
	p.streakRSI.reset()
	p.streak = 0
	p.rocRing.reset()
	p.prevClose = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *crsiParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	// 分量一：收盘价的 RSI。直接驱动一份私有 rsiParam（它按 t.bars 取价）。
	p.rsi.advance(t, g)

	if !p.hasPrev {
		p.prevClose, p.hasPrev = k.Close, true
		p.ck = g
		return
	}

	// 分量二：Streak 的 RSI。Streak 值不在 K 线上，所以用 wilderRSI 收派生值。
	switch {
	case k.Close > p.prevClose:
		if p.streak > 0 {
			p.streak++
		} else {
			p.streak = 1
		}
	case k.Close < p.prevClose:
		if p.streak < 0 {
			p.streak--
		} else {
			p.streak = -1
		}
	default:
		p.streak = 0
	}
	p.streakRSI.next(p.streak)

	// 分量三：ROC(1) 在最近 n 个值里的百分位。
	roc := 0.0
	if p.prevClose != 0 {
		roc = (k.Close - p.prevClose) / p.prevClose
	}
	rank := p.rocRing.percentRank(roc, g)
	p.rocRing.push(roc, g)

	p.prevClose = k.Close

	// 三个分量都就绪时才输出平均值；否则先记 0（暖机期）。
	if p.rsi.init && p.streakRSI.init && p.rocRing.ready() {
		p.val = (p.rsi.val + p.streakRSI.val + rank) / 3
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *crsiParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	if p.ck >= 0 && start > p.ck+1 {
		p.reset()
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// ConnorsRSI 返回最新一根 K 线的 ConnorsRSI，取值 0–100。
//
// 对应 cinar 的 momentum.ConnorsRsi（默认 3 / 2 / 100）。
// 典型用法 ta.ConnorsRSI(3, 2, 100)。
//
// 它把三个短期超买超卖分量取算术平均（见 crsiParam 的说明）。Connors 本人的
// 规则是 CRSI < 5 买入、> 95 卖出，配合 2 根以上的持仓周期 —— 是典型的
// 短线均值回归策略，不适合当趋势信号。
//
// 由于百分位那一路要攒够 rankPeriod 根，暖机期约 100 根。
// 窗口内不足 rankPeriod 根时返回 0，不报错。
func (t *Ta) ConnorsRSI(rsiPeriod, streakRsiPeriod, rankPeriod int) (float64, error) {
	if rsiPeriod < 1 || streakRsiPeriod < 1 || rankPeriod < 2 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.crsiParam(rsiPeriod, streakRsiPeriod, rankPeriod)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) crsiParam(rsiPeriod, streakRsiPeriod, rankPeriod int) *crsiParam {
	for _, p := range t.crsiParams {
		if p.rsiPeriod == rsiPeriod && p.streakRsiPeriod == streakRsiPeriod && p.rankPeriod == rankPeriod {
			return p
		}
	}
	p := newCRSIParam(rsiPeriod, streakRsiPeriod, rankPeriod)
	t.crsiParams = append(t.crsiParams, p)
	return p
}
