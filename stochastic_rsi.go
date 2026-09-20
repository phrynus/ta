package main

// stochRsiParam 是一个具体周期 n 的随机 RSI 运行状态。
//
//	StochRSI = (RSI_n - min_n(RSI)) / (max_n(RSI) - min_n(RSI))
//
// 对应 cinar 的 momentum.StochasticRsi（默认 14，RSI 与极值窗口同周期）。
// 注意 cinar **不乘 100**，所以输出是 0–1 而不是 0–100。
//
// 复用：RSI 那一层直接用一份私有 rsiParam 的递推（与本包 Ta.RSI 同公式、
// 同为 Wilder 平滑），再把它的输出喂进两个 winExt —— 也就是"对 RSI 序列
// 再做一次随机指标"。
//
// 状态是 O(n)：一份 rsiParam（常数大小）加两个 n 槽 winExt。
type stochRsiParam struct {
	n int

	rsi    rsiParam
	hi, lo winExt

	val float64
	ck  int64
}

func newStochRSIParam(n int) *stochRsiParam {
	return &stochRsiParam{
		n:   n,
		rsi: rsiParam{n: n, src: SrcClose, ck: -1},
		hi:  newWinExt(n),
		lo:  newWinExt(n),
		ck:  -1,
	}
}

func (p *stochRsiParam) reset() {
	p.rsi.reset()
	p.hi.reset()
	p.lo.reset()
	p.val = 0
	p.ck = -1
}

func (p *stochRsiParam) bar(t *Ta, g int64) {
	p.rsi.advance(t, g)
	v := p.rsi.val

	p.hi.push(v, g)
	p.lo.push(v, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	if !okHi || !okLo || hi <= lo {
		p.val = 0.5 // 与 cinar 的 SafeDivide 兜底一致（RSI 窗口内完全不动）
		p.ck = g
		return
	}
	p.val = (v - lo) / (hi - lo)
	p.ck = g
}

func (p *stochRsiParam) advance(t *Ta, upto int64) {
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

// StochasticRSI 返回最新一根 K 线的随机 RSI，取值 0–1（**不是 0–100**）。
//
// 对应 cinar 的 momentum.StochasticRsi（默认 14）。
// 典型用法 ta.StochasticRSI(14)。
//
// 它把 RSI 再归一化到"最近 n 根 RSI 的区间"里，所以比 RSI 灵敏得多：
// RSI 钝化在 70 附近时，StochRSI 还能在 0/1 之间来回摆。代价是噪声大，
// 通常要配合平滑（再做一次 SMA/EMA）或只看极值区（>0.9 / <0.1）。
//
// 窗口内不足 2n-1 根时返回 0.5，不报错。
func (t *Ta) StochasticRSI(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.stochRsiParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) stochRsiParam(n int) *stochRsiParam {
	for _, p := range t.stochRsiParams {
		if p.n == n {
			return p
		}
	}
	p := newStochRSIParam(n)
	t.stochRsiParams = append(t.stochRsiParams, p)
	return p
}
