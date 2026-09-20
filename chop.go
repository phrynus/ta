package main

import "math"

// chopParam 是一个具体周期 n 的 CHOP 运行状态。
//
//	CHOP = 100 · log10( Σ_n(TR) / (max_n(High) - min_n(Low)) ) / log10(n)
//
// 对应 cinar 的 volatility.Chop（默认 14）。分子是 n 根真实波幅之和（走过的
// 路程），分母是同期最高最低价之差（净位移），比值越大说明价格在原地来回折腾
// 而不是单边走 —— 所以 CHOP 高 = 震荡市、低 = 趋势市。
//
// 用 **log10**（不是 ln）；分母为 0（窗口内完全平盘）时返回 0。
//
// 状态是 O(n)：一个 TR 的 winSum 加两个 winExt（n=14 时约 300 B）。
type chopParam struct {
	n int

	trSum winSum
	hi    winExt
	lo    winExt

	val float64
	ck  int64
}

func newChopParam(n int) *chopParam {
	return &chopParam{n: n, trSum: newWinSum(n), hi: newWinExt(n), lo: newWinExt(n), ck: -1}
}

func (p *chopParam) reset() {
	p.trSum.reset()
	p.hi.reset()
	p.lo.reset()
	p.val = 0
	p.ck = -1
}

func (p *chopParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	trSum := p.trSum.push(trueRangeOf(t, g), g)
	p.hi.push(k.High, g)
	p.lo.push(k.Low, g)

	if !p.trSum.ready() {
		p.val = 0
		p.ck = g
		return
	}
	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	if !okHi || !okLo {
		p.val = 0
		p.ck = g
		return
	}
	if rng := hi - lo; rng != 0 {
		p.val = 100 * math.Log10(trSum/rng) / math.Log10(float64(p.n))
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *chopParam) advance(t *Ta, upto int64) {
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

// CHOP 返回最新一根 K 线的震荡指数，取值约 0–100（高 = 震荡，低 = 趋势）。
//
// 对应 cinar 的 volatility.Chop（默认 14）。典型用法 ta.CHOP(14)。
//
// 用法上它是个**过滤器**而不是信号：CHOP 高于 60 时把趋势策略关掉、
// 低于 40 时把均值回归策略关掉，比用它本身做多空判断有效得多。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 每根一次 O(n) 极值扫描，全程零分配。
//
// 窗口内不足 n 根时返回 0，不报错。n 必须 >= 2（log10(1) = 0 会让公式退化）。
func (t *Ta) CHOP(n int) (float64, error) {
	if n < 2 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.chopParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) chopParam(n int) *chopParam {
	for _, p := range t.chopParams {
		if p.n == n {
			return p
		}
	}
	p := newChopParam(n)
	t.chopParams = append(t.chopParams, p)
	return p
}
