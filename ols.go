package main

// winOLS 是"最近 n 个值对时间做一元线性回归"的通用窗口。
//
// 移动最小二乘（MLS）、移动线性回归（MLR）、投影摆动（PO）、Chande 预测摆动
// （CFO）都建立在同一个窗口回归上，所以这里做成一个可复用的原语。
//
// 关键技巧：**自变量取"距最新根的偏移" d（最新根 d=0，最旧根 d=n-1），
// 而不是窗口内的序号 1..n。** 因为用 d 作自变量时，窗口每滑动一格，所有保留
// 元素的 d 都恰好加 1，于是 Σ d·y 可以 O(1) 递推：
//
//	dist_new = dist_old + sum_old - n·y_离开          （推导见 push 的注释）
//
// 反过来若用 1..n 作自变量，滑动时每个元素的权重都变，Σ x·y 没法增量维护，
// 每根就得重扫 n 个槽。
//
// 状态是 O(n)（一个环）加两个滚动和，与 K 线根数无关；每根 O(1)、零分配。
//
// 斜率口径：slope() 返回的是**每根向前的斜率**（d 增大方向是往回，所以要取负），
// 与 cinar 用 x=1..n 时算出的 m 同号同量。
type winOLS struct {
	n      int
	ring   []float64
	sum    float64 // Σ y
	dist   float64 // Σ d·y
	filled int
}

func newWinOLS(n int) winOLS {
	return winOLS{n: n, ring: make([]float64, n)}
}

func (w *winOLS) init(n int) {
	if w.n != n || len(w.ring) != n {
		w.n = n
		w.ring = make([]float64, n)
	}
	w.reset()
}

func (w *winOLS) reset() {
	clear(w.ring)
	w.sum, w.dist = 0, 0
	w.filled = 0
}

func (w *winOLS) ready() bool { return w.filled >= w.n }

// push 把 y 写进全局序号 g 的槽位。
//
// 递推推导（设推进前的窗口是 [g-n .. g-1]，推进后是 [g-n+1 .. g]）：
//
//	保留元素的新 d' = d + 1；离开的是第 g-n 根（d = n-1）；新元素 d = 0。
//	dist_new = Σ_保留 (d+1)·y = Σ_保留 d·y + Σ_保留 y
//	         = (dist_old - (n-1)·y_离开) + (sum_old - y_离开)
//	         = dist_old + sum_old - n·y_离开
//
// 暖机期（窗口没满）没有元素离开，只有"全部右移一格"这一项，所以单独一个分支。
func (w *winOLS) push(y float64, g int64) {
	slot := int(g % int64(w.n))
	if w.filled < w.n {
		w.dist += w.sum // 已存在的元素 d 全部加 1，新元素 d = 0
		w.sum += y
		w.ring[slot] = y
		w.filled++
		return
	}
	old := w.ring[slot]
	w.dist += w.sum - float64(w.n)*old
	w.sum += y - old
	w.ring[slot] = y
}

// mean 返回窗口均值；未满窗返回 0。
func (w *winOLS) mean() float64 {
	if w.filled < w.n {
		return 0
	}
	return w.sum / float64(w.n)
}

// slope 返回每根向前的回归斜率（Δy/Δbar）；未满窗返回 0。
//
// 分母 n·Σd² - (Σd)² 对 n >= 2 恒正（等于 n²(n²-1)/12），不会退化。
func (w *winOLS) slope() float64 {
	if w.filled < w.n {
		return 0
	}
	nf := float64(w.n)
	sumD := nf * (nf - 1) / 2
	sumDD := (nf - 1) * nf * (2*nf - 1) / 6
	denom := nf*sumDD - sumD*sumD
	// dist 是 Σ d·y（d 往回增大），所以"每根向前"的斜率是它的相反数。
	return -(nf*w.dist - sumD*w.sum) / denom
}

// fit 返回回归线在**最新一根**上的拟合值（即 cinar 的 MLR）；未满窗返回 0。
func (w *winOLS) fit() float64 {
	if w.filled < w.n {
		return 0
	}
	return w.mean() + w.slope()*float64(w.n-1)/2
}

// intercept 返回把自变量写成窗口内序号 1..n 时的截距 b（即 cinar 的 MLS 的 b）；
// 未满窗返回 0。
//
//	b = mean - m·mean(x) = mean - m·(n+1)/2
func (w *winOLS) intercept() float64 {
	if w.filled < w.n {
		return 0
	}
	return w.mean() - w.slope()*float64(w.n+1)/2
}
