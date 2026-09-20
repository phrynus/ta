package main

// smaParam 是一个具体 (周期, 价格源) 组合的 SMA 运行状态。
//
// SMA（Simple Moving Average，简单移动平均）是最近 n 根源值的算术平均。状态是
// O(n)：一个 n 槽的环形窗口加一个滚动和，n=25 时 200 B，与 K 线根数无关。
//
//	SMA_i = (src_{i-n+1} + ... + src_i) / n
//
// 求和靠"进出相抵"维持：进一根、出第 g-n 根，每根只做一次加减，O(1)，与 n 无关 ——
// 这正是它和 KDJ 的分工差别，KDJ 求极值、极值不可减，只能每根扫描 rsv 个槽。
//
// 代价是浮点累积误差：长期运行后 sum 与"重新求一遍窗口和"会有极小的差异（价格量级
// 2500、n=25 实测：10 万根 3e-11，200 万根 9e-11 —— 只按随机游走的速度缓慢增长，比
// 价格的最小变动小 9~10 个数量级）。要绝对精确只能每根重扫 n 个槽，这里按 O(1) 取舍
// （KDJSMA 那三条输出线也是同一套取舍）。
type smaParam struct {
	n   int
	src string

	// ring 是最近 n 根源值的环形窗口：槽位按全局序号取模定位，g % n 这个槽上一次
	// 正好是第 g-n 根写的，所以"要减掉的那一根"就是 ring[g%n]，不需要额外记录位置。
	ring   []float64
	sum    float64 // ring 里 n 个值之和
	filled int     // 已经写入多少根（上限 n）

	val float64 // 当前 SMA
	ck  int64   // 已计算到的全局序号；-1 表示还没算过
}

func newSMAParam(n int, src string) *smaParam {
	return &smaParam{
		n:    n,
		src:  src,
		ring: make([]float64, n),
		ck:   -1,
	}
}

// reset 清空窗口（保留已分配的 ring）。
//
// ring 必须一起清空：滚动和的正确性依赖"还没写过的槽是 0"（暖机期就是靠它让 sum
// 只累加不扣除）。
func (p *smaParam) reset() {
	clear(p.ring)
	p.sum = 0
	p.filled = 0
	p.val = 0
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 前提：p.ck <= g，且窗口里要么是"第 g-1 根之前的连续 n 根"，要么是被清空过的
// 冷启动状态。advance 会在断档时先 reset，来保证这一点。
//
// 每根的成本是 1 次取值 + 1 次取模 + 1 次加减，零分配、无 map。
func (p *smaParam) bar(t *Ta, g int64) {
	slot := int(g % int64(p.n))
	v := t.bars[t.slot(g)].price(p.src)
	p.sum += v - p.ring[slot] // 暖机期 ring[slot] 还是 0，于是只进不出
	p.ring[slot] = v
	if p.filled < p.n {
		p.filled++
	}
	if p.filled >= p.n {
		p.val = p.sum / float64(p.n)
	}
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)。这里与 ATR/RSI/OBV 有一个刻意的差别：
// 那些是递推量（第 i 个值由第 i-1 个值推出来），中间断了就接着累加，跳过的根只
// 影响一次增量；SMA 是窗口量（值只取决于最近 n 根），中间断了之后环形窗口里留的是
// "别的根"的值，再按 g%n 去减就会减错，所以断档时直接清空重来。
//
// 重来的语义是确定的：从窗口最早一根重新累积，结果与在同一份数据上冷启动完全
// 一致（窗口内够 n 根时）。
func (p *smaParam) advance(t *Ta, upto int64) {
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

// SMA 返回最新一根 K 线的简单移动平均。
//
// 默认使用 SrcClose；要指定其他源传第二个参数，例如：
//
//	sma, _ := ta.SMA(20)           // 收盘价
//	sma, _ := ta.SMA(20, SrcOpen)  // 开盘价
//	sma, _ := ta.SMA(20, SrcVolume) // 成交量
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做常数次运算，全程零分配。
//
// 窗口内不足 n 根时返回 0 且不报错（和 ATR / KDJ / RSI 未满窗记 0 一致）；
// 要判断值是否有效，自己看窗口长度是否 >= n。
func (t *Ta) SMA(n int, src ...string) (float64, error) {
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

	p := t.smaParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// smaParam 取出（或惰性创建）某个 (周期, 价格源) 组合的状态。
//
// 和其他指标一样：组合数通常只有个位数，线性扫描几个 int/字符串比较比查 map 快，
// 也省掉了一处 GC 根。
func (t *Ta) smaParam(n int, src string) *smaParam {
	for _, p := range t.smaParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newSMAParam(n, src)
	t.smaParams = append(t.smaParams, p)
	return p
}
