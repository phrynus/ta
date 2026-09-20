package main

import "math"

// stdevParam 是一个具体 (周期, 价格源) 组合的移动标准差运行状态。
//
// 与 cinar 的 MovingStd 一致，用的是**总体标准差**（除以 n，不是 n-1），
// 也就是 TA-Lib 的 STDDEV(..., "population")：
//
//	Std = sqrt( Σ(x_i - mean)² / n ) = sqrt( Σx²/n - (Σx/n)² )
//
// 用 Σx 与 Σx² 两个滚动和，每根 O(1)、与 n 无关，状态是 O(n) 的环（n=20 时 160 B），
// 与 K 线根数无关。
//
// 代价是浮点相消：价格量级 2500、n=20 时 Σx² ≈ 1.25e8，两个大数相减会丢掉低位
// 有效数字（相对误差约 1e-8 量级，比价格最小变动小很多，但比 smaParam 的 3e-11
// 要差）。这是"每根 O(1)"换来的，和 smaParam 的取舍同类。
//
// 方差理论上非负，但相消之后可能算出极小的负数，取 sqrt 前钳到 0。
// 窗口内完全平盘时结果为 0（不是 NaN）。
//
// 布林带 / 带宽 / %B / Z-Score / 历史波动率都复用这一份状态。
type stdevParam struct {
	n   int
	src string

	ring   []float64
	sum    float64 // Σx
	sumSq  float64 // Σx²
	filled int

	val float64 // 当前标准差
	ck  int64   // 已计算到的全局序号；-1 表示还没算过
}

func newStdevParam(n int, src string) *stdevParam {
	return &stdevParam{n: n, src: src, ring: make([]float64, n), ck: -1}
}

func (p *stdevParam) reset() {
	clear(p.ring)
	p.sum, p.sumSq = 0, 0
	p.filled = 0
	p.val = 0
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
func (p *stdevParam) bar(t *Ta, g int64) {
	v := t.bars[t.slot(g)].price(p.src)

	slot := int(g % int64(p.n))
	old := p.ring[slot]
	p.sum += v - old
	p.sumSq += v*v - old*old
	p.ring[slot] = v
	if p.filled < p.n {
		p.filled++
	}

	if p.filled < p.n {
		p.val = 0
		p.ck = g
		return
	}
	nf := float64(p.n)
	mean := p.sum / nf
	variance := p.sumSq/nf - mean*mean
	if variance < 0 {
		variance = 0 // 浮点相消导致的极小负数，按 0 处理
	}
	p.val = math.Sqrt(variance)
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 断档时清空重来：标准差是窗口量，两个滚动和都只对"最近 n 根"成立。
func (p *stdevParam) advance(t *Ta, upto int64) {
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

// MovingStd 返回最新一根 K 线的移动标准差（总体标准差）。
//
// 对应 cinar 的 volatility.MovingStd（默认周期 1，等于逐根的零）。
// 布林带族与 Z-Score 内部复用同一份状态，所以
//
//	std, _ := ta.MovingStd(20)
//	bb, _ := ta.BollingerBands(20, 2)
//
// 不会把同一个窗口的方差算两遍。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n 根时返回 0 且不报错。
func (t *Ta) MovingStd(n int, src ...string) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.stdevParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// stdevParam 取出（或惰性创建）某个 (周期, 价格源) 组合的状态。
func (t *Ta) stdevParam(n int, src string) *stdevParam {
	for _, p := range t.stdevParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newStdevParam(n, src)
	t.stdevParams = append(t.stdevParams, p)
	return p
}

// stdevSeries 是作用在**派生序列**上的移动标准差。
//
// 历史波动率要对收益率序列（Δc/c）求标准差，那个序列不在 K 线上；
// 与 wmaSeries 的存在理由相同。算法与 stdevParam 一致。
type stdevSeries struct {
	n      int
	ring   []float64
	sum    float64
	sumSq  float64
	filled int
	val    float64
}

func newStdevSeries(n int) stdevSeries {
	return stdevSeries{n: n, ring: make([]float64, n)}
}

func (w *stdevSeries) reset() {
	clear(w.ring)
	w.sum, w.sumSq = 0, 0
	w.filled = 0
	w.val = 0
}

// push 把派生值 v 写进全局序号 g 的槽位，返回推进后的标准差（未满窗为 0）。
func (w *stdevSeries) push(v float64, g int64) float64 {
	slot := int(g % int64(w.n))
	old := w.ring[slot]
	w.sum += v - old
	w.sumSq += v*v - old*old
	w.ring[slot] = v
	if w.filled < w.n {
		w.filled++
	}
	if w.filled < w.n {
		w.val = 0
		return 0
	}
	nf := float64(w.n)
	mean := w.sum / nf
	variance := w.sumSq/nf - mean*mean
	if variance < 0 {
		variance = 0
	}
	w.val = math.Sqrt(variance)
	return w.val
}
