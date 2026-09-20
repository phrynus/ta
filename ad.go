package main

// adParam 是 AD 的运行状态。
//
// AD（Accumulation/Distribution，累积/派发线）把资金流成交量按根累加起来：
//
//	AD_i = AD_{i-1} + MFV_i
//
// 状态是常数大小（16 B），与 K 线根数无关。它是**累计量**：窗口左移不改
// 已经给出的值，指标被冷落后也只接着累加（和 OBV 的处理方式一样）。
//
// AD 没有参数组合，所以整个 Ta 只有一份状态，直接内嵌一个值字段（同 obv）：
// 没有查找、没有指针、没有堆分配。
//
// 与 OBV 的分工：OBV 只用收盘涨跌的符号决定成交量往哪边加，AD 用收盘在当根
// 区间里的相对位置给成交量加权，信息量更大、也更平滑。
type adParam struct {
	val  float64 // 当前 AD（累计值）
	init bool    // 是否已经用窗口最早一根起头
	ck   int64   // 已计算到的全局序号；-1 表示还没算过
}

func (p *adParam) reset() {
	p.val = 0
	p.init = false
	p.ck = -1
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 累计量只需要 MFV，而 MFV 逐根独立，所以没有任何暖机期 —— 窗口最早的一根
// 就有值（从 0 起累加，等价于把首根之前的 AD 当作 0）。
func (p *adParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.val += mfmOf(k) * k.Volume
	p.init = true
	p.ck = g
}

func (p *adParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// AD 返回最新一根 K 线的累积/派发线。
//
// 对应 cinar 的 volume.Ad（无参数）。
//
// AD 是绝对累计量、没有归一化，所以只有相对变化（斜率、与价格的背离）有意义：
// 冷启动时把窗口最早一根之前的 AD 当作 0，因此同一个品种在不同窗口长度下算出的
// 绝对值不同；要跨窗口比较，请用两次取值之差。
//
// 窗口里的第一根就有值，不存在暖机期。窗口为空时返回 errNoData。
func (t *Ta) AD() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	if t.ad.ck < t.g {
		t.ad.advance(t, t.g)
	}
	return t.ad.val, nil
}
