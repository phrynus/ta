package main

// vwmaParam 是一个具体周期 n 的 VWMA 运行状态。
//
//	VWMA = Σ_n(Close · Volume) / Σ_n(Volume)
//
// 对应 cinar 的 trend.Vwma（默认 20）。
//
// 与 SMA 的差别：SMA 给每根等权，VWMA 按成交量加权 —— 放量的那几根对均线
// 影响更大，所以它更贴近"大多数成交发生的价位"。这也是它与 VWAP（窗口型
// 加权均价）的差别：两者公式完全一样，只是 VWAP 是 volume 包的叫法、
// VWMA 是 trend 包的叫法，本包各留一份状态以便两边的默认周期独立。
//
// 与 cinar 一致，窗口成交量和为 0 时输出 **0**（不是沿用前值）—— 这一点与
// VWAP 的 carry-forward 行为不同，cinar 的源码注释把它标为已知限制。
//
// 状态是 O(n)：两个 winSum，n=20 时约 320 B。
type vwmaParam struct {
	n int

	num winSum // Σ Close·Volume
	den winSum // Σ Volume

	val float64
	ck  int64
}

func newVWMAParam(n int) *vwmaParam {
	return &vwmaParam{n: n, num: newWinSum(n), den: newWinSum(n), ck: -1}
}

func (p *vwmaParam) reset() {
	p.num.reset()
	p.den.reset()
	p.val = 0
	p.ck = -1
}

func (p *vwmaParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.num.push(k.Close*k.Volume, g)
	den := p.den.push(k.Volume, g)

	if den != 0 {
		p.val = p.num.sum / den
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *vwmaParam) advance(t *Ta, upto int64) {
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

// VWMA 返回最新一根 K 线的成交量加权移动平均。
//
// 对应 cinar 的 trend.Vwma（默认 20）。典型用法 ta.VWMA(20)。
//
// 用法上它常被拿来和普通均线比：价格在 VWMA 之上而在 SMA 之下，说明上涨是
// 放量推动的（更可信）；反过来则说明上涨靠缩量。也可以直接把它当均线用。
//
// 窗口内不足 n 根时返回的是部分窗口的加权均价（分子分母同窗，比值自洽），
// 成交量和为 0 时返回 0。
func (t *Ta) VWMA(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.vwmaParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) vwmaParam(n int) *vwmaParam {
	for _, p := range t.vwmaParams {
		if p.n == n {
			return p
		}
	}
	p := newVWMAParam(n)
	t.vwmaParams = append(t.vwmaParams, p)
	return p
}
