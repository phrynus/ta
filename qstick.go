package main

// qstickParam 是一个具体周期 n 的 Qstick 运行状态。
//
//	QS = SMA_n(Close - Open)
//
// 对应 cinar 的 momentum.Qstick（默认 20）。
//
// 实体长度（收-开）的移动平均：持续为正说明多头在连续把价格从开盘推高，
// 是趋势的"体温计"。窗口和作用于派生序列（实体长度），用 winSum。
//
// 状态 O(n)，与 K 线根数无关。
type qstickParam struct {
	n   int
	sum winSum

	val float64
	ck  int64
}

func newQstickParam(n int) *qstickParam {
	return &qstickParam{n: n, sum: newWinSum(n), ck: -1}
}

func (p *qstickParam) reset() {
	p.sum.reset()
	p.val = 0
	p.ck = -1
}

func (p *qstickParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	sum := p.sum.push(k.Close-k.Open, g)
	if p.sum.ready() {
		p.val = sum / float64(p.n)
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *qstickParam) advance(t *Ta, upto int64) {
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

// Qstick 返回最新一根 K 线的 Qstick 值（实体长度的移动平均）。
//
// 对应 cinar 的 momentum.Qstick（默认 20）。典型用法 ta.Qstick(20)。
//
// 零轴穿越表示多空力量易手；把它当"趋势过滤器"（只在 Qstick 同号时做多/做空）
// 比当入场信号更稳 —— 它本身没有超买超卖的概念。
//
// 窗口内不足 n 根时返回 0，不报错。
func (t *Ta) Qstick(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.qstickParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) qstickParam(n int) *qstickParam {
	for _, p := range t.qstickParams {
		if p.n == n {
			return p
		}
	}
	p := newQstickParam(n)
	t.qstickParams = append(t.qstickParams, p)
	return p
}
