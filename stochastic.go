package main

import "fmt"

// StochValue 是一根 K 线的随机指标取值。
//
// 单序列版（Stochastic / SlowStochastic）与 HLC 三价版（StochasticOscillator）
// 都是两条线 %K / %D，所以共用同一个值类型。
type StochValue struct {
	K float64
	D float64
}

func (v StochValue) String() string {
	return fmt.Sprintf("K: %.4f, D: %.4f", v.K, v.D)
}

// stochK 按"窗口极值归一化"算出 %K，取不到时给中性值 50。
//
//	%K = (v - min_n) / (max_n - min_n) * 100
//
// 窗口没攒满、或窗口内最高等于最低（完全平盘）时返回 50 —— 与 cinar 在分母为 0
// 时 SafeDivide(..., 0.5)*100 的兜底一致，保证返回值始终有限。
//
// 它是 Stochastic / SlowStochastic / StochasticOscillator 三个指标的公共底座，
// 所以放在 Stochastic 这一份文件里由另外两个引用（同 mfmOf 的做法）。
func stochK(v float64, hi, lo float64, ok bool) float64 {
	if !ok || hi <= lo {
		return 50
	}
	return (v - lo) / (hi - lo) * 100
}

// stochParam 是一个具体 (极值周期, D 周期) 组合的随机指标运行状态。
//
// 单序列版：%K 的窗口极值取自**同一个序列**（这里是收盘价），真正的 HLC 版在
// stochastic_oscillator.go。
//
//	%K = (v - min_n(v)) / (max_n(v) - min_n(v)) * 100
//	%D = SMA_d(%K)
//
// 对应 cinar 的 trend.Stochastic（默认 Period=10、%D 的 SMA 周期 3）。
//
// 状态是 O(n + d)：两个 winExt 加一个对 %K 的 winSum。
type stochParam struct {
	n, d int

	hi winExt
	lo winExt
	kd winSum // Σ %K，用于 %D

	val StochValue
	ck  int64
}

func newStochParam(n, d int) *stochParam {
	return &stochParam{n: n, d: d, hi: newWinExt(n), lo: newWinExt(n), kd: newWinSum(d), ck: -1}
}

func (p *stochParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.kd.reset()
	p.val = StochValue{}
	p.ck = -1
}

func (p *stochParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].Close
	p.hi.push(v, g)
	p.lo.push(v, g)

	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	k := stochK(v, hi, lo, okHi && okLo)

	dSum := p.kd.push(k, g)
	d := 0.0
	if p.kd.ready() {
		d = dSum / float64(p.d)
	}
	p.val = StochValue{K: k, D: d}
	p.ck = g
}

func (p *stochParam) advance(t *Ta, upto int64) {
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

// Stochastic 返回最新一根 K 线的随机指标 %K / %D（单序列版，用收盘价）。
//
// 对应 cinar 的 trend.Stochastic（默认 Period=10、%D 的 SMA 周期 3）。
// 典型用法 ta.Stochastic(10, 3)。
//
// 与 KDJ 的分工：KDJ 是对 %K/%D 再做一次 2/3 平滑的递推变种（K/D 从 50 出发），
// Stochastic 是教科书原版（%D 用算术 SMA）。想要 HLC 三价的版本用
// StochasticOscillator。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。窗口内不足 n 根时 %K 记 50、%D 记 0，不报错。
func (t *Ta) Stochastic(n, d int) (StochValue, error) {
	if n < 1 || d < 1 {
		return StochValue{}, errBadParams
	}
	if t.count == 0 {
		return StochValue{}, errNoData
	}

	p := t.stochParam(n, d)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) stochParam(n, d int) *stochParam {
	for _, p := range t.stochParams {
		if p.n == n && p.d == d {
			return p
		}
	}
	p := newStochParam(n, d)
	t.stochParams = append(t.stochParams, p)
	return p
}
