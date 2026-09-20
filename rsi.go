package main

// rsiParam 是一个具体 (周期, 价格源) 组合的 RSI 运行状态。
//
// RSI（Relative Strength Index，相对强弱指标）本质是"平均涨幅"和"平均跌幅"两条
// 平行的 Wilder 平滑，只需要记住这两个平均数、初值阶段的累加和、以及算到哪个序号，
// 状态是常数大小（约 88 B），与 K 线根数无关。
//
// 递推式（Wilder 平滑，等价于 n 周期的 RMA，与 TA-Lib 一致）：
//
//	delta_i  = src_i - src_{i-1}
//	gain_i   = max(delta_i, 0)
//	loss_i   = max(-delta_i, 0)
//	avgGain  = mean(gain_1..gain_n)                 ← 初值：前 n 个涨幅的简单平均
//	avgLoss  = mean(loss_1..loss_n)
//	avgGain_i = ((n-1) * avgGain_{i-1} + gain_i) / n   ← 之后的 Wilder 平滑
//	avgLoss_i = ((n-1) * avgLoss_{i-1} + loss_i) / n
//	RSI       = 100 * avgGain / (avgGain + avgLoss)
//
// 用 100 * avgGain/(avgGain+avgLoss) 而不是 100 - 100/(1 + avgGain/avgLoss)：
// 两者数学上等价，但前者在 avgLoss == 0（连续上涨）时自然给出 100，不需要为除零
// 单独分支，也少一次除法。
//
// 前收不单独存字段：窗口内全局序号 g 的上一根就是 g-1，只要 g > 窗口起点，
// bars[slot(g-1)] 就是它（和 ATR 的处理方式一样）。
//
// 对比旧实现式的做法（把每根的 RSI 写进 map[string]interface{}）：为了能读到最新
// 一根，1000 根要多花约 360 KB（per-bar map + bucket + float64 装箱），而这里
// 整份状态 88 B，且不产生任何堆分配。
//
// 滑窗对它透明：全局序号只增不减，已经算过的根永远不需要重算；窗口左移既不改
// 已经返回过的数值，也不需要搬运历史。
type rsiParam struct {
	n   int
	src string

	avgGain float64 // 平滑后的平均涨幅
	avgLoss float64 // 平滑后的平均跌幅
	sumGain float64 // 初值阶段的涨幅累加
	sumLoss float64 // 初值阶段的跌幅累加
	seen    int     // 初值阶段已经累加的 delta 个数
	init    bool    // avgGain/avgLoss 是否已经有效
	val     float64 // 当前 RSI
	ck      int64   // 已计算到的全局序号；-1 表示还没算过
}

func (p *rsiParam) reset() {
	p.avgGain = 0
	p.avgLoss = 0
	p.sumGain = 0
	p.sumLoss = 0
	p.seen = 0
	p.init = false
	p.val = 0
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 前提：p.ck <= g，并且 g 的上一根还在窗口里（g > t.base）或者 g 就是窗口最早的
// 一根（g == t.base）。advance 会把起点夹进窗口，因此这个前提总是成立。
//
// 每根的成本是 1 次减法 + 1 次乘加 + 1 次除法，零分配、无切片、无 map。
func (p *rsiParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	// g == t.base 时上一根已经被移出窗口，拿不到前收，delta 无从定义：
	// 这一根不计入平均，于是 RSI 的第一个取值出现在窗口第 n+1 根上，
	// 与 TA-Lib（需要 n+1 个价格才出第一个 RSI）一致。
	if g == t.base {
		p.ck = g
		return
	}
	delta := k.price(p.src) - t.bars[t.slot(g-1)].price(p.src)

	gain, loss := delta, 0.0
	if delta <= 0 {
		gain, loss = 0, -delta
	}

	if p.init {
		// Wilder 平滑：两根平行递推，各自一次乘加。
		p.avgGain = (float64(p.n-1)*p.avgGain + gain) / float64(p.n)
		p.avgLoss = (float64(p.n-1)*p.avgLoss + loss) / float64(p.n)
	} else {
		// 初值阶段：先攒够 n 个 delta，取简单平均作为起点。
		p.sumGain += gain
		p.sumLoss += loss
		p.seen++
		if p.seen < p.n {
			p.ck = g
			return
		}
		p.avgGain = p.sumGain / float64(p.seen)
		p.avgLoss = p.sumLoss / float64(p.seen)
		p.init = true
	}

	if total := p.avgGain + p.avgLoss; total > 0 {
		p.val = 100 * p.avgGain / total
	} else {
		// 全平盘：n 根里一次涨跌都没有，涨跌幅都是 0。数学上是 0/0，
		// 这里取中性值 50（既不超买也不超卖），保证返回值始终是有限数。
		p.val = 50
	}
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)：正常增量场景只算新来的那 1 根；
// 窗口已经滑过了未计算的区间时（指标被冷落了超过 max 根），就从窗口最早的
// 一根开始补，已累积的 avgGain/avgLoss 不重置。
func (p *rsiParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// RSI 返回最新一根 K 线的相对强弱指标，取值 0–100。
//
// 对应 Pine 的 ta.rsi(source, length)：ta.RSI(14)。
// 默认使用 SrcClose；要指定其他源传第二个参数，例如：
//
//	rsi, _ := ta.RSI(14)         // 收盘价
//	rsi, _ := ta.RSI(6, SrcOpen) // 开盘价
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做常数次运算，全程零分配。
//
// 冷启动时窗口里的第一根拿不到前收、不参与平均，所以暖机锚点是"第一次计算时窗口
// 的最早一根"，与 EMA / ATR 同理。
//
// 窗口内不足 n+1 根时 avgGain/avgLoss 还没攒够，返回 0 且不报错（和 ATR 未满窗
// 记 0、KDJ 未满窗记 0 一致）；要判断值是否有效，用 t.Len() > n 或 t.Cap() > n
// 自行检查。
func (t *Ta) RSI(n int, src ...string) (float64, error) {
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

	p := t.rsiParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// rsiParam 取出（或惰性创建）某个 (周期, 价格源) 组合的状态。
//
// 组合数通常只有个位数，线性扫描几个 int/字符串比较比查 map 快，
// 也省掉了一处 GC 根，和 EMA/KDJ/ATR 的做法一致。
func (t *Ta) rsiParam(n int, src string) *rsiParam {
	for _, p := range t.rsiParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := &rsiParam{n: n, src: src, ck: -1}
	t.rsiParams = append(t.rsiParams, p)
	return p
}
