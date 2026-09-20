package main

// obvParam 是 OBV 的运行状态。
//
// OBV（On-Balance Volume，能量潮）把成交量按收盘价的涨跌方向带符号累加起来，
// 只需要记住"当前累计值"和"算到哪个序号"，状态是常数大小（约 24 B），与 K 线根数
// 无关；量价关系看的是它的斜率和它与价格的背离，也就是只看相对变化。
//
// 递推式（与 Pine 的 ta.obv / TA-Lib 的 OBV 一致）：
//
//	close_i > close_{i-1} → OBV_i = OBV_{i-1} + volume_i
//	close_i < close_{i-1} → OBV_i = OBV_{i-1} - volume_i
//	close_i == close_{i-1} → OBV_i = OBV_{i-1}      ← 平盘不加不减
//
// OBV 没有参数组合，所以整个 Ta 只有一份状态，直接内嵌一个值字段（见 ta.go）：
// 不需要按参数查找、不需要惰性创建、也没有指针和堆分配。
//
// 前收不单独存字段：窗口内全局序号 g 的上一根就是 g-1，只要 g > 窗口起点，
// bars[slot(g-1)] 就是它（和 ATR / RSI 的处理方式一样）。
//
// 对比旧实现式的做法（把每根的 OBV 写进 map[string]interface{}）：为了能读到最新
// 一根，1000 根要多花约 360 KB（per-bar map + bucket + float64 装箱），而这里整份
// 状态 24 B，且不产生任何堆分配。
//
// 滑窗对它透明：全局序号只增不减，已经算过的根永远不需要重算；窗口左移既不改
// 已经返回过的数值，也不需要搬运历史。
type obvParam struct {
	val  float64 // 当前 OBV（累计值）
	init bool    // 是否已经用窗口最早一根的成交量起头
	ck   int64   // 已计算到的全局序号；-1 表示还没算过
}

func (p *obvParam) reset() {
	p.val = 0
	p.init = false
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 前提：p.ck <= g，并且 g 的上一根还在窗口里（g > t.base）或者 g 就是窗口最早的
// 一根（g == t.base）。advance 会把起点夹进窗口，因此这个前提总是成立。
//
// 每根的成本是 1 次比较 + 1 次加减，零分配、无切片、无 map。
func (p *obvParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if g == t.base {
		// 窗口最早的一根拿不到前收，增量的方向无从判断：
		//   - 冷启动时用它自己的成交量起头（OBV 的常见起点）；
		//   - 窗口已经滑过未计算的区间时只是跳过这一根，已累积的 OBV 不重置
		//     （和 ATR 保留累加值、只把首根当缺省值处理是同一个取舍）。
		if !p.init {
			p.val = k.Volume
			p.init = true
		}
		p.ck = g
		return
	}
	switch prev := t.bars[t.slot(g-1)].Close; {
	case k.Close > prev:
		p.val += k.Volume
	case k.Close < prev:
		p.val -= k.Volume
		// 平盘：不加不减。
	}
	p.ck = g
}

// advance 把状态推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)：正常增量场景只算新来的那 1 根；
// 窗口已经滑过了未计算的区间时（指标被冷落了超过 max 根），就从窗口最早的
// 一根开始补，已累积的 OBV 不重置。
func (p *obvParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// OBV 返回最新一根 K 线的能量潮（累计成交量）。
//
// 对应 Pine 的 ta.obv：ta.OBV()。没有参数，收盘价和成交量都取自 K 线本身。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做常数次运算，全程零分配。
//
// OBV 是绝对累计量，没有做归一化，因此只有相对变化（斜率、与价格的背离）有意义：
// 冷启动时以"第一次计算时窗口的最早一根"的成交量起头，所以同一个品种在不同窗口
// 长度下算出的绝对值不同；要跨窗口比较，请用两次取值之差。
//
// 窗口里的第一根就有值（拿不到前收，用它的成交量起头），不存在暖机期。
// 窗口为空时返回 errNoData。
func (t *Ta) OBV() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	if t.obv.ck < t.g {
		t.obv.advance(t, t.g)
	}
	return t.obv.val, nil
}
