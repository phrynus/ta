package main

// winRing 是一个 n 槽的原始值环形缓冲：只负责"记住最近 n 根"，不做任何计算。
//
// 它存在的理由是有一批指标要的是**某个更早位置的原值**，而不是窗口统计量 ——
// Slope 要看第 g-n 根的收盘、KAMA 要看第 g-ErPeriod 根的收盘。这些用
// winSum / winExt 都表达不了。
//
// 槽位按全局序号取模定位（同 smaParam / kdjParam）：第 g 根的槽是 g%n，
// 而第 g-n 根的槽也是 g%n，所以"被顶掉的那一根"天然就在同一个位置上，
// 不需要额外记录位置。
type winRing struct {
	n      int
	ring   []float64
	filled int
}

func newWinRing(n int) winRing {
	return winRing{n: n, ring: make([]float64, n)}
}

func (r *winRing) init(n int) {
	if r.n != n || len(r.ring) != n {
		r.n = n
		r.ring = make([]float64, n)
	}
	r.reset()
}

func (r *winRing) reset() {
	clear(r.ring)
	r.filled = 0
}

func (r *winRing) push(v float64, g int64) {
	r.ring[int(g%int64(r.n))] = v
	if r.filled < r.n {
		r.filled++
	}
}

func (r *winRing) ready() bool { return r.filled >= r.n }

// at 返回全局序号 g 往回数 back 根的值（back 必须 < n）。
//
// 窗口还没攒满时返回 0 —— 与本包"未满窗记 0"的约定一致，同时也避免了一个
// 真实存在的陷阱：窗口没满时 g-back 可能是负数，而 Go 的 % 会保留被除数的
// 符号，直接取模会得到负下标并 panic（ROC / Slope 在第一次调用时就会踩到）。
//
// 想区分"值真的是 0"与"还没算出来"，自己看 ready()。
func (r *winRing) at(g int64, back int) float64 {
	if r.filled < r.n || back >= r.n {
		return 0
	}
	idx := g - int64(back)
	if idx < 0 {
		return 0
	}
	return r.ring[int(idx%int64(r.n))]
}

// percentRank 返回 v 在"最近 n 个值"里的百分位（0–100）。
//
//	rank = 小于 v 的个数 * 100 / (n-1)
//
// 与 cinar 的 helper.PercentRank 一致：只和**之前的** n-1 个值比较（不含自己），
// 分母是 n-1，所以最大可能值是 100。窗口没攒满时返回 0。
//
// 调用时机约定：先算 rank 再把当前值 push 进去（这样窗口里正好是前 n-1 个值）。
// 每根扫一遍 n 个槽：O(n)，与 KDJ 求极值的取舍同类；ConnorsRSI 的第三个分量
// 用它算 ROC(1) 的分位。
func (r *winRing) percentRank(v float64, g int64) float64 {
	if !r.ready() || r.n < 2 {
		return 0
	}
	count := 0
	// 跳过最新的一格（那就是 v 自己），只比它之前的 n-1 个值。
	for i := 1; i < r.n; i++ {
		if r.at(g, i) < v {
			count++
		}
	}
	return float64(count) * 100 / float64(r.n-1)
}
