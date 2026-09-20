package main

import "math"

// mcginleyParam 是一个具体周期 n 的 McGinley Dynamic 运行状态。
//
//	MD_0 = Close_0
//	MD_i = MD_{i-1} + (Close_i - MD_{i-1}) / ( n · (Close_i / MD_{i-1})^4 )
//
// 对应 cinar 的 trend.McGinleyDynamic（默认 14）。
//
// 这个公式是 McGinley 为"修掉均线在快速行情里跟不上"设计的：分母里的
// (Close/MD)^4 让平滑系数随价格偏离自动变化 —— 价格远高于均线时分母变大、
// 均线走得慢（避免被假突破带跑）；价格贴近均线时分母接近 n、均线走得快。
// 所以它是一条**自适应的 EMA**。
//
// 状态是常数大小（约 32 B）。MD_{i-1} 为 0 时直接令 MD = Close
// （避免除零与幂溢出，与 cinar 的处理一致）。第一根就有值，没有暖机期。
type mcginleyParam struct {
	n int

	val  float64
	init bool
	ck   int64
}

func newMcGinleyParam(n int) *mcginleyParam {
	return &mcginleyParam{n: n, ck: -1}
}

func (p *mcginleyParam) reset() {
	p.val = 0
	p.init = false
	p.ck = -1
}

func (p *mcginleyParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	if !p.init || p.val == 0 {
		p.val = close
		p.init = true
		p.ck = g
		return
	}
	ratio := close / p.val
	p.val += (close - p.val) / (float64(p.n) * math.Pow(ratio, 4))
	p.ck = g
}

func (p *mcginleyParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// McGinleyDynamic 返回最新一根 K 线的 McGinley 动态均线。
//
// 对应 cinar 的 trend.McGinleyDynamic（默认 14）。
// 典型用法 ta.McGinleyDynamic(14)。
//
// 与 EMA 的分工：同样的周期下它更贴价、几乎不产生"均线离价格太远"的钝化，
// 代价是快速行情里会略微过冲。很多交易者用它替代 EMA 做趋势跟踪的中轨。
//
// 窗口里的第一根就有值，不存在暖机期。窗口为空时返回 errNoData。
func (t *Ta) McGinleyDynamic(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.mcginleyParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) mcginleyParam(n int) *mcginleyParam {
	for _, p := range t.mcginleyParams {
		if p.n == n {
			return p
		}
	}
	p := newMcGinleyParam(n)
	t.mcginleyParams = append(t.mcginleyParams, p)
	return p
}
