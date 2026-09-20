package main

import "math"

// tsiParam 是一个具体 (第一级平滑, 第二级平滑) 组合的 TSI 运行状态。
//
//	Δ     = Close_i - Close_{i-1}
//	PCDS  = EMA_second( EMA_first(Δ) )        ← 对"有向动量"做两级 EMA
//	APCDS = EMA_second( EMA_first(|Δ|) )      ← 对"动量绝对值"做同样的两级 EMA
//	TSI   = 100 · PCDS / APCDS
//
// 对应 cinar 的 trend.Tsi（默认 First=25、Second=13）。
//
// 注意顺序：**25 在内层、13 在外层**（cinar 的字段名就是 First/Second 这个顺序），
// 与 MACD 那种"快在外、慢在内"的惯例不同，抄错会让曲线明显不同。
//
// 分母为 0（价格完全不动）时取 **0**，不是 NaN —— 与 cinar 的 SafeDivide 兜底一致。
//
// 状态是常数大小（四个 emaParam + 前收，约 300 B），与 K 线根数无关。
type tsiParam struct {
	first, second int

	pcds1, pcds2   emaParam // Δ 的两级
	apcds1, apcds2 emaParam // |Δ| 的两级

	prevClose float64
	hasPrev   bool

	val float64
	ck  int64
}

func newTSIParam(first, second int) *tsiParam {
	a1 := 2.0 / float64(first+1)
	a2 := 2.0 / float64(second+1)
	return &tsiParam{
		first:  first,
		second: second,
		pcds1:  emaParam{alpha: a1, ck: -1},
		pcds2:  emaParam{alpha: a2, ck: -1},
		apcds1: emaParam{alpha: a1, ck: -1},
		apcds2: emaParam{alpha: a2, ck: -1},
		ck:     -1,
	}
}

func (p *tsiParam) reset() {
	p.pcds1.reset()
	p.pcds2.reset()
	p.apcds1.reset()
	p.apcds2.reset()
	p.prevClose = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *tsiParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	if !p.hasPrev {
		// 窗口最早的一根拿不到前收，Δ 无从定义：跳过这一根。
		p.prevClose, p.hasPrev = close, true
		p.ck = g
		return
	}
	delta := close - p.prevClose
	p.prevClose = close

	p.pcds1.next(delta, g)
	p.pcds2.next(p.pcds1.val, g)
	p.apcds1.next(math.Abs(delta), g)
	p.apcds2.next(p.apcds1.val, g)

	if p.apcds2.val != 0 {
		p.val = 100 * p.pcds2.val / p.apcds2.val
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *tsiParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// TSI 返回最新一根 K 线的真实强度指标，取值约 -100 – 100。
//
// 对应 cinar 的 trend.Tsi（默认 25 / 13）。典型用法 ta.TSI(25, 13)。
//
// 原理：分子是"平滑后的净动量"、分母是"平滑后的动量绝对值总和"，所以 TSI
// 是"方向明确程度"的度量 —— 反复震荡时正负动量互相抵消，TSI 贴近 0；
// 单边行情里两者接近，TSI 冲到 ±100。它比 RSI 更平滑（两级 EMA），
// 代价是暖机更长。
//
// 窗口里的第一根不参与计算，所以暖机锚点是"第一次计算时窗口的最早一根"。
// 窗口内不足 first+second+1 根时返回 0，不报错。
func (t *Ta) TSI(first, second int) (float64, error) {
	if first < 1 || second < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.tsiParam(first, second)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) tsiParam(first, second int) *tsiParam {
	for _, p := range t.tsiParams {
		if p.first == first && p.second == second {
			return p
		}
	}
	p := newTSIParam(first, second)
	t.tsiParams = append(t.tsiParams, p)
	return p
}
