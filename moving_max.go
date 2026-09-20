package main

// movingMaxParam 是一个具体 (周期, 价格源) 组合的 MovingMax 运行状态。
//
//	Max = max_n(src)
//
// 对应 cinar 的 trend.MovingMax。
//
// 注意 cinar 的 MovingMax **没有默认周期常量**（NewMovingMax() 返回 Period=0，
// 退化成"全序列 running max"）；本包一律要求显式传周期。
//
// 极值不可减，所以每根扫一遍 n 个槽：每根 O(n)、零分配，状态 O(n)，
// 与 K 线根数无关（同 KDJ 求 RSV 极值的取舍）。
//
// 它是 Donchian 通道、ChandelierExit、Stochastic 族、Aroon、UlcerIndex 的底座，
// 不过那些指标各自持有自己的 winExt（窗口的源不一样：high / low / close），
// 所以这里只服务 Ta.MovingMax 本身。
type movingMaxParam struct {
	n   int
	src string

	ext winExt

	val float64
	ck  int64
}

func newMovingMaxParam(n int, src string) *movingMaxParam {
	return &movingMaxParam{n: n, src: src, ext: newWinExt(n), ck: -1}
}

func (p *movingMaxParam) reset() {
	p.ext.reset()
	p.val = 0
	p.ck = -1
}

func (p *movingMaxParam) bar(t *Ta, g int64) {
	p.ext.push(t.bars[t.slot(g)].price(p.src), g)
	if v, ok := p.ext.max(); ok {
		p.val = v
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *movingMaxParam) advance(t *Ta, upto int64) {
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

// MovingMax 返回最新一根 K 线的 n 期最高值。
//
// 对应 cinar 的 trend.MovingMax。典型用法 ta.MovingMax(20) 或
// ta.MovingMax(20, SrcHigh)。
//
// 与 DonchianChannel 的分工：Donchian 同时给上下轨与中轨，MovingMax 只给一个
// 序列的窗口最高值 —— 所以它能作用在任意价格源上（成交量、开盘价…），
// 而 Donchian 固定用 high/low。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n 根时返回 0，不报错。
func (t *Ta) MovingMax(n int, src ...string) (float64, error) {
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

	p := t.movingMaxParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) movingMaxParam(n int, src string) *movingMaxParam {
	for _, p := range t.movingMaxParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newMovingMaxParam(n, src)
	t.movingMaxParams = append(t.movingMaxParams, p)
	return p
}
