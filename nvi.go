package main

// nviParam 是一个具体起点值的 NVI 运行状态。
//
// NVI（Negative Volume Index，负成交量指标）只在**成交量比前一根减少**时才
// 跟随价格变化，其余时候原地不动：
//
//	r_i  = (Close_i - Close_{i-1}) / Close_{i-1}
//	dv_i = Volume_i - Volume_{i-1}
//	dv_i <= 0（含相等）→ NVI_i = NVI_{i-1} · (1 + r_i)
//	否则                → NVI_i = NVI_{i-1}
//
// 起点是 Initial（默认 1000），而 1000 本身不会被输出：第一个输出是第 2 根上
// 按上面规则作用后的值。
//
// 状态是常数大小（约 48 B），与 K 线根数无关。累计量：窗口左移不改已给出的值。
type nviParam struct {
	initial float64

	val       float64
	hasPrev   bool
	prevClose float64
	prevVol   float64
	ck        int64
}

func newNVIParam(initial float64) *nviParam {
	return &nviParam{initial: initial, val: initial, ck: -1}
}

func (p *nviParam) reset() {
	p.val = p.initial
	p.hasPrev = false
	p.prevClose, p.prevVol = 0, 0
	p.ck = -1
}

func (p *nviParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		p.prevClose, p.prevVol, p.hasPrev = k.Close, k.Volume, true
		p.ck = g
		return
	}
	if dv := k.Volume - p.prevVol; dv <= 0 && p.prevClose != 0 {
		p.val *= 1 + (k.Close-p.prevClose)/p.prevClose
	}
	p.prevClose, p.prevVol = k.Close, k.Volume
	p.ck = g
}

func (p *nviParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// NVI 返回最新一根 K 线的负成交量指标。
//
// 对应 cinar 的 volume.Nvi（起点默认 1000）。典型用法 ta.NVI(1000)。
//
// 经典用法（Fosback）：NVI 在它的 1 年移动均线之上时，说明"缩量日的买盘"
// 在主导，是牛市特征；反之是熊市。所以通常要再对 NVI 取一条长均线。
//
// NVI 是绝对累计量、没有归一化，只有相对变化（斜率、与价格的背离）有意义：
// 冷启动时从 initial 出发，所以同一个品种在不同窗口长度下算出的绝对值不同。
//
// 窗口里的第一根只用于算变化量、不产生新值，因此暖机锚点是"第一次计算时窗口的
// 最早一根"。窗口内不足 2 根时返回起点值且不报错。
func (t *Ta) NVI(initial float64) (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.nviParam(initial)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) nviParam(initial float64) *nviParam {
	for _, p := range t.nviParams {
		if p.initial == initial {
			return p
		}
	}
	p := newNVIParam(initial)
	t.nviParams = append(t.nviParams, p)
	return p
}
