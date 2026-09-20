package main

// wmaParam 是一个具体 (周期, 价格源) 组合的 WMA 运行状态。
//
// WMA（Weighted Moving Average，线性加权移动平均）给最近的一根最大权重 n，
// 最旧的一根权重 1：
//
//	WMA = Σ_{k=1..n} k · u_k / (n(n+1)/2)
//
// 其中 u_1 是窗口**最旧**的一根、u_n 是**最新**的一根。
//
// 权重是线性的，所以"进出相抵"那招不成立（新值进来时所有旧值的权重都变了），
// 只能每根扫一遍 n 个槽：每根 O(n)、零分配，状态大小 O(n) 且与 K 线根数无关。
// 这一点和 KDJ 求极值的取舍相同。
//
// cinar 的 Wma 是 HMA、CoppockCurve、KST 之外被复用的基础算子；本包同样把它
// 做成独立的参数化状态，供 HMA / Coppock 复用。
type wmaParam struct {
	n   int
	src string

	ring   []float64
	filled int

	val float64 // 当前 WMA；未满窗记 0
	ck  int64   // 已计算到的全局序号；-1 表示还没算过
}

func newWMAParam(n int, src string) *wmaParam {
	return &wmaParam{n: n, src: src, ring: make([]float64, n), ck: -1}
}

func (p *wmaParam) reset() {
	clear(p.ring)
	p.filled = 0
	p.val = 0
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 前提：p.ck <= g，且窗口里要么是连续的 n 根，要么刚被清空过。advance 会在
// 断档时先 reset 来保证这一点（WMA 是窗口量，环里留着别的根就会加权错）。
func (p *wmaParam) bar(t *Ta, g int64) {
	p.ring[int(g%int64(p.n))] = t.bars[t.slot(g)].price(p.src)
	if p.filled < p.n {
		p.filled++
	}
	if p.filled < p.n {
		// 未满窗：槽位里还有没写过的 0，加权和没有意义，记 0
		//（cinar 的 Wma 同样在未满窗时输出 0，随后被 Skip 丢掉）。
		p.val = 0
		p.ck = g
		return
	}

	var sum float64
	for i := 0; i < p.n; i++ {
		// i 是"距最新根的偏移"，所以权重是 n-i：i=0（最新）权重 n。
		sum += float64(p.n-i) * p.ring[int((g-int64(i))%int64(p.n))]
	}
	p.val = sum / (float64(p.n) * float64(p.n+1) / 2)
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)。断档时直接清空重来：WMA 是窗口量，
// 值只取决于最近 n 根，环里留的是"别的根"的值，接着按 g%n 加权就会算错。
// 重来的语义是确定的：从窗口最早一根重新累积，结果与在同一份数据上冷启动一致。
func (p *wmaParam) advance(t *Ta, upto int64) {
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

// WMA 返回最新一根 K 线的线性加权移动平均。
//
// cinar 的 trend.Wma，也是 HMA / Coppock Curve 的底层算子。
//
// 默认使用 SrcClose；要指定其他源传第二个参数，例如：
//
//	wma, _ := ta.WMA(20)         // 收盘价
//	wma, _ := ta.WMA(10, SrcLow) // 最低价
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做一次 O(n) 加权求和，全程零分配。
//
// 窗口内不足 n 根时返回 0 且不报错（和 SMA 未满窗记 0 一致）。
func (t *Ta) WMA(n int, src ...string) (float64, error) {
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

	p := t.wmaParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// wmaParam 取出（或惰性创建）某个 (周期, 价格源) 组合的状态。
func (t *Ta) wmaParam(n int, src string) *wmaParam {
	for _, p := range t.wmaParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newWMAParam(n, src)
	t.wmaParams = append(t.wmaParams, p)
	return p
}

// wmaOf 返回作用在**派生序列**上的 WMA 状态。
//
// HMA 的内层要对 2*WMA(n/2) - WMA(n) 这个派生值再取一次 WMA，Coppock 要对
// 两个 ROC 之和取 WMA —— 这些值都不在 K 线上，走不了 wmaParam 的价格源，
// 所以需要一份"源值由调用方给"的独立状态。src 只作为查找键。
//
// 它和 wmaParam 是同一套算法，只是 bar 改成收值；为了不把两份代码放一起混淆，
// 这里用一个独立的窄结构，仅支持派生序列场景。
type wmaSeries struct {
	n      int
	ring   []float64
	filled int
	val    float64
}

func newWMASeries(n int) wmaSeries {
	return wmaSeries{n: n, ring: make([]float64, n)}
}

func (w *wmaSeries) reset() {
	clear(w.ring)
	w.filled = 0
	w.val = 0
}

// push 把派生值 v 写进全局序号 g 的槽位，返回推进后的 WMA（未满窗为 0）。
func (w *wmaSeries) push(v float64, g int64) float64 {
	w.ring[int(g%int64(w.n))] = v
	if w.filled < w.n {
		w.filled++
	}
	if w.filled < w.n {
		w.val = 0
		return 0
	}

	var sum float64
	for i := 0; i < w.n; i++ {
		sum += float64(w.n-i) * w.ring[int((g-int64(i))%int64(w.n))]
	}
	w.val = sum / (float64(w.n) * float64(w.n+1) / 2)
	return w.val
}
