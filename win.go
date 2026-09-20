package main

// winSum 是"最近 n 个值的和"的通用窗口，供需要窗口和的指标复用。
//
// 和 smaParam 是同一套取舍，只是源值由调用方给出（不是 K 线上的价格源）：
// 很多指标的窗口作用在**派生序列**上（MFV、TP·V、close-open、|Δc| …），
// 这些值不在 K 线里，没法走 t.bars[].price(src)。
//
// 槽位按全局序号取模定位：进一根、出第 g-n 根，每根 O(1)，与 n 无关。
// 暖机期 ring 里没写过的槽是 0，"只进不出"天然成立，所以不需要额外分支。
//
// 代价同 smaParam：长期运行后 sum 与"重新求一遍窗口和"有极小的浮点差异。
type winSum struct {
	n      int
	ring   []float64
	sum    float64
	filled int
}

func newWinSum(n int) winSum {
	return winSum{n: n, ring: make([]float64, n)}
}

// init 按周期准备好环并清零。
//
// 存在的意义是让参数结构体能被整体赋值拷贝（拷贝后 ring 会与源共享底层数组，
// 所以调用方在拷贝之后必须 init 一次来拿到自己的一份）。
func (w *winSum) init(n int) {
	if w.n != n || len(w.ring) != n {
		w.n = n
		w.ring = make([]float64, n)
	}
	w.reset()
}

func (w *winSum) reset() {
	clear(w.ring)
	w.sum = 0
	w.filled = 0
}

// push 把 v 写进全局序号 g 的槽位，返回推进后的窗口和。
func (w *winSum) push(v float64, g int64) float64 {
	slot := int(g % int64(w.n))
	w.sum += v - w.ring[slot]
	w.ring[slot] = v
	if w.filled < w.n {
		w.filled++
	}
	return w.sum
}

// ready 报告窗口是否已经攒满 n 根。
func (w *winSum) ready() bool { return w.filled >= w.n }

// mean 返回窗口均值；窗口没满时返回 0（与本包"未满窗记 0"的约定一致）。
func (w *winSum) mean() float64 {
	if w.filled < w.n {
		return 0
	}
	return w.sum / float64(w.n)
}

// winExt 是"最近 n 个值的极值"的通用窗口，供需要窗口最高/最低的指标复用。
//
// 极值不可减，只能每根扫一遍 n 个槽（同 kdjParam 对 RSV 窗口的取舍）：
// 每根 O(n)、零分配，状态大小 O(n) 且与 K 线根数无关。
//
// 和 winSum 一样收的是调用方给的派生值，所以同一个类型既能求价格的极值、
// 也能求某个指标输出序列的极值（Aroon 求 high/low、Fisher 求 hl2、
// UlcerIndex 求 close 的滚动最高 …）。
type winExt struct {
	n      int
	ring   []float64
	filled int
}

func newWinExt(n int) winExt {
	return winExt{n: n, ring: make([]float64, n)}
}

func (w *winExt) init(n int) {
	if w.n != n || len(w.ring) != n {
		w.n = n
		w.ring = make([]float64, n)
	}
	w.reset()
}

func (w *winExt) reset() {
	clear(w.ring)
	w.filled = 0
}

// push 把 v 写进全局序号 g 的槽位。
func (w *winExt) push(v float64, g int64) {
	w.ring[int(g%int64(w.n))] = v
	if w.filled < w.n {
		w.filled++
	}
}

func (w *winExt) ready() bool { return w.filled >= w.n }

// max 返回窗口内最大值；窗口没满时返回 false。
func (w *winExt) max() (float64, bool) {
	if w.filled < w.n {
		return 0, false
	}
	m := w.ring[0]
	for i := 1; i < w.n; i++ {
		if w.ring[i] > m {
			m = w.ring[i]
		}
	}
	return m, true
}

// min 返回窗口内最小值；窗口没满时返回 false。
func (w *winExt) min() (float64, bool) {
	if w.filled < w.n {
		return 0, false
	}
	m := w.ring[0]
	for i := 1; i < w.n; i++ {
		if w.ring[i] < m {
			m = w.ring[i]
		}
	}
	return m, true
}

// argMax 返回窗口内最大值距最新根 g 的偏移（0 表示就是最新根）。
//
// 并列时取**最近**的一根（从最新根往回扫，用严格大于比较），与 cinar 的
// helper.MaxSince / MinSince 一致 —— Aroon 依赖这个并列规则。
// 窗口没满时返回 -1。
func (w *winExt) argMax(g int64) int {
	if w.filled < w.n {
		return -1
	}
	best, off := w.ring[int(g%int64(w.n))], 0
	for i := 1; i < w.n; i++ {
		v := w.ring[int((g-int64(i))%int64(w.n))]
		if v > best {
			best, off = v, i
		}
	}
	return off
}

// argMin 返回窗口内最小值距最新根 g 的偏移，并列取最近的一根；未满窗返回 -1。
func (w *winExt) argMin(g int64) int {
	if w.filled < w.n {
		return -1
	}
	best, off := w.ring[int(g%int64(w.n))], 0
	for i := 1; i < w.n; i++ {
		v := w.ring[int((g-int64(i))%int64(w.n))]
		if v < best {
			best, off = v, i
		}
	}
	return off
}

// span 返回窗口内 (最大值 - 最小值)；未满窗返回 false。
//
// 一大批指标要的都是这个区间（Stochastic 的分母、CHOP 的分母、
// AccelerationBands 的 H-L 思路同源），一次扫描同时拿两个极值。
func (w *winExt) span() (float64, bool) {
	if w.filled < w.n {
		return 0, false
	}
	hi, lo := w.ring[0], w.ring[0]
	for i := 1; i < w.n; i++ {
		if v := w.ring[i]; v > hi {
			hi = v
		} else if v < lo {
			lo = v
		}
	}
	return hi - lo, true
}
