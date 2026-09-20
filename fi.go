package main

// fiParam 是一个具体周期 n 的 FI 运行状态。
//
// FI（Force Index，强力指数）把"价格变化"和"成交量"乘在一起，衡量推动价格的
// 力量大小：
//
//	raw_i = (Close_i - Close_{i-1}) · Volume_i
//	FI    = EMA_n(raw)
//
// 平滑用的是普通 EMA（与 Ta.EMA 同一条平滑：第一个值直接取源值，alpha = 2/(n+1)），
// 不是 Wilder 平滑。因为源是派生序列、不在 K 线上，这里持有一份私有的 emaParam。
//
// 状态是常数大小（约 80 B），与 K 线根数无关。
type fiParam struct {
	n int

	ema       emaParam
	prevClose float64
	hasPrev   bool

	val float64
	ck  int64
}

func newFIParam(n int) *fiParam {
	return &fiParam{n: n, ema: emaParam{alpha: 2.0 / float64(n+1), ck: -1}, ck: -1}
}

func (p *fiParam) reset() {
	p.ema.reset()
	p.prevClose = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *fiParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	if !p.hasPrev {
		p.prevClose, p.hasPrev = k.Close, true
		p.ck = g
		return
	}
	raw := (k.Close - p.prevClose) * k.Volume
	p.prevClose = k.Close

	p.ema.next(raw, g)
	p.val = p.ema.val
	p.ck = g
}

func (p *fiParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// FI 返回最新一根 K 线的强力指数。
//
// 对应 cinar 的 volume.Fi（默认 13）。典型用法 ta.FI(13)。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。
//
// 窗口里的第一根拿不到前收，不参与平滑，所以暖机锚点是"第一次计算时窗口的
// 最早一根"，与 EMA / ATR 同理。窗口内不足 n+1 根时返回部分窗口的结果；
// 要判断有效性，看窗口长度是否 >= n+1。
func (t *Ta) FI(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.fiParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) fiParam(n int) *fiParam {
	for _, p := range t.fiParams {
		if p.n == n {
			return p
		}
	}
	p := newFIParam(n)
	t.fiParams = append(t.fiParams, p)
	return p
}
