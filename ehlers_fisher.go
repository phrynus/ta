package main

import "math"

// fisherClamp 是费雪变换里归一化值的截断上限。
//
// 取 0.999 而不是 1：x = ±1 时 ln((1+x)/(1-x)) 发散，截断保证输出有限。
// Fisher 与 EhlersFisher 两个版本共用这个常数，所以放在这一份文件里。
const fisherClamp = 0.999

// ehlersFisherParam 是一个具体周期 n 的 Ehlers 费雪变换运行状态。
//
// 价格源是 (High+Low)/2：
//
//	norm = (hl2 - min_n) / (max_n - min_n)            ∈ [0,1]
//	V1   = 0.66·(norm-0.5) + 0.67·V1_prev             ← 注意不是 0.33/0.67 的互补
//	V1   截断到 [-0.999, 0.999]
//	Fisher = 0.25·ln((1+V1)/(1-V1)) + 0.5·Fisher_prev
//
// 对应 cinar 的 momentum.EhlersFisher（默认 10）。它是**递推平滑版**：与简化版
// Fisher（无递归、只做一次 ln）输出完全不同，与 TradingView / TA-Lib 的
// Fisher Transform 更接近。
//
// 系数 0.66 / 0.67 之和是 1.33 而不是 1，看着像笔误，但 cinar 就是这么写的
// （等价于 0.33·2·(norm-0.5) + 0.67·V1_prev 的展开），这里照抄以保持逐位一致。
//
// 状态是 O(n)：两个 winExt 加三个标量。
type ehlersFisherParam struct {
	n int

	hi winExt
	lo winExt

	v1     float64
	fisher float64

	val float64
	ck  int64
}

func newEhlersFisherParam(n int) *ehlersFisherParam {
	return &ehlersFisherParam{n: n, hi: newWinExt(n), lo: newWinExt(n), ck: -1}
}

func (p *ehlersFisherParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.v1 = 0
	p.fisher = 0
	p.val = 0
	p.ck = -1
}

func (p *ehlersFisherParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	hl2 := (k.High + k.Low) * 0.5
	p.hi.push(hl2, g)
	p.lo.push(hl2, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	norm := 0.5
	if okHi && okLo && hi > lo {
		norm = (hl2 - lo) / (hi - lo)
	}

	p.v1 = 0.66*(norm-0.5) + 0.67*p.v1
	if p.v1 > fisherClamp {
		p.v1 = fisherClamp
	} else if p.v1 < -fisherClamp {
		p.v1 = -fisherClamp
	}
	p.fisher = 0.25*math.Log((1+p.v1)/(1-p.v1)) + 0.5*p.fisher
	p.val = p.fisher
	p.ck = g
}

func (p *ehlersFisherParam) advance(t *Ta, upto int64) {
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

// EhlersFisher 返回最新一根 K 线的 Ehlers 费雪变换。
//
// 对应 cinar 的 momentum.EhlersFisher（默认 10）。典型用法 ta.EhlersFisher(10)。
//
// 费雪变换把"价格在区间里的位置"从有界的 [0,1] 映射到近似正态的实数域，所以
// 极值处会出现尖锐的峰，转折点比 RSI 更早、更醒目；代价是噪声也被一起放大，
// 通常要配合阈值（例如 ±1.5）过滤。
//
// 窗口内不足 n 根时用的是 [0,1] 的中性位置，不报错。
func (t *Ta) EhlersFisher(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.ehlersFisherParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) ehlersFisherParam(n int) *ehlersFisherParam {
	for _, p := range t.ehlersFisherParams {
		if p.n == n {
			return p
		}
	}
	p := newEhlersFisherParam(n)
	t.ehlersFisherParams = append(t.ehlersFisherParams, p)
	return p
}
