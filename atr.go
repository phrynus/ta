package main

// atrParam 是一个具体周期 n 的 ATR 运行状态。
//
// ATR（Average True Range，平均真实波幅）只需要记住三个数：上一个 ATR 值、
// 用于求初值的 TR 累加和、以及已经累加了多少根。状态是常数大小（约 48 B），
// 与 K 线根数无关，和 EMA 一样属于"滑动透明"的指标。
//
// 递推式（Wilder 平滑，等价于 n 周期的 RMA）：
//
//	TR_i  = max(High_i - Low_i, |High_i - prevClose|, |prevClose - Low_i|)
//	ATR_0 = mean(TR_1..TR_n)            ← 初值：前 n 个 TR 的简单平均
//	ATR_i = ((n-1) * ATR_{i-1} + TR_i) / n
//
// prevClose 不单独存字段：窗口内全局序号 g 的上一根就是 g-1，
// 只要 g > 窗口起点，bars[slot(g-1)].Close 就是它，一个字段都省了。
//
// 这个状态是可复用的：Supertrend 需要 ATR(atrPeriod) 时不会另起一份，
// 而是通过 t.atrParam(n) 拿到同一个实例逐根驱动（见 supertrend.go），
// 于是同一周期的 TR 递推只跑一遍，也不多占内存。
type atrParam struct {
	n int

	val  float64 // 当前 ATR
	sum  float64 // 初值阶段的 TR 累加
	seen int     // 初值阶段已经累加的 TR 个数
	init bool    // val 是否已经有效
	ck   int64   // 已计算到的全局序号；-1 表示还没算过
}

func (p *atrParam) reset() {
	p.val = 0
	p.sum = 0
	p.seen = 0
	p.init = false
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含），供逐根驱动的调用方使用。
//
// 前提：p.ck <= g，并且 g 的上一根还在窗口里（g > t.base）或者 g 就是窗口
// 最早的一根（g == t.base）。advance 会把起点夹进窗口，Supertrend 逐根
// 驱动时也满足这个前提。
//
// 每根的成本是 3 次比较 + 1 次乘加，零分配、无切片、无 map。
func (p *atrParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	// 真实波幅：当日振幅，以及两个跳空方向的缺口。
	tr := k.High - k.Low
	if g > t.base {
		prevClose := t.bars[t.slot(g-1)].Close
		if d := k.High - prevClose; d > tr {
			tr = d
		}
		if d := prevClose - k.Low; d > tr {
			tr = d
		}
	}
	// g == t.base 时上一根已经被移出窗口，拿不到前收，
	// 退化成 High-Low（和 TA-Lib 对首根的处理一致）。

	if p.init {
		p.val = (float64(p.n-1)*p.val + tr) / float64(p.n)
	} else {
		// 初值阶段：先攒够 n 个 TR，取简单平均作为 ATR 起点。
		p.sum += tr
		p.seen++
		if p.seen >= p.n {
			p.val = p.sum / float64(p.seen)
			p.init = true
		}
	}
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)：正常增量场景只算新来的那 1 根；
// 窗口已经滑过了未计算的区间时（指标被冷落了超过 max 根），就从窗口最早的
// 一根开始补，已累积的 ATR 不重置。
func (p *atrParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// ATR 返回最新一根 K 线的平均真实波幅。
//
// 典型用法是 ta.ATR(14)。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号
// 继续，只对新增的根做常数次运算，全程零分配。
//
// 冷启动时窗口里的第一根拿不到前收，TR 退化为 High-Low（与 TA-Lib 一致），
// 因此 ATR 的暖机锚点是"第一次计算时窗口的最早一根"，与 EMA 同理。
//
// 窗口内不足 n 根时返回 0 且不报错（和 KDJ 未满窗记 0 一致）；要判断值是否
// 有效，用 t.Len() >= n 或 t.Cap() >= n 自行检查。
func (t *Ta) ATR(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.atrParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// atrParam 取出（或惰性创建）某个周期的状态。
//
// 组合数通常只有个位数，线性扫描几个 int 比较比查 map 快，
// 也省掉了一处 GC 根，和 EMA/KDJ 的做法一致。
func (t *Ta) atrParam(n int) *atrParam {
	for _, p := range t.atrParams {
		if p.n == n {
			return p
		}
	}
	p := &atrParam{n: n, ck: -1}
	t.atrParams = append(t.atrParams, p)
	return p
}
