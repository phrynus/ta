package main

// t3Param 是一个具体 (周期, 体积因子) 组合的 Tillson T3 运行状态。
//
//	六级同周期 EMA 串联：e1 = EMA_n(Close)，e2 = EMA_n(e1) … e6 = EMA_n(e5)
//	T3 = c1·e6 + c2·e5 + c3·e4 + c4·e3
//
// 系数由体积因子 a 决定（Tillson 原始定义）：
//
//	c1 = -a³
//	c2 = 3a² + 3a³
//	c3 = -6a² - 3a - 3a³
//	c4 = 1 + 3a + 3a² + a³
//
// 四个系数之和恒为 1，所以 T3 是价格的无偏平滑。
//
// 对应 cinar 的 trend.T3（默认 Period=5、VolumeFactor=0.7）。
//
// 与 TEMA 的关系：TEMA 是"三级 + 3/-3/+1 系数"，T3 是"六级 + 由 a 决定的
// 四系数"。a 越大越平滑、越滞后；a=0.7 是 Tillson 的推荐值。
//
// 状态是常数大小（六个 emaParam，约 380 B），与 K 线根数无关。
// 每根 6 次乘加，零分配。
type t3Param struct {
	n int
	a float64

	c1, c2, c3, c4 float64
	stages         [6]emaParam

	val float64
	ck  int64
}

func newT3Param(n int, a float64) *t3Param {
	p := &t3Param{n: n, a: a, ck: -1}
	alpha := 2.0 / float64(n+1)
	for i := range p.stages {
		p.stages[i] = emaParam{alpha: alpha, ck: -1}
	}
	a2 := a * a
	a3 := a2 * a
	p.c1 = -a3
	p.c2 = 3*a2 + 3*a3
	p.c3 = -6*a2 - 3*a - 3*a3
	p.c4 = 1 + 3*a + 3*a2 + a3
	return p
}

func (p *t3Param) reset() {
	for i := range p.stages {
		p.stages[i].reset()
	}
	p.val = 0
	p.ck = -1
}

func (p *t3Param) bar(t *Ta, g int64) {
	x := t.bars[t.slot(g)].Close
	for i := range p.stages {
		p.stages[i].next(x, g)
		x = p.stages[i].val
	}
	p.val = p.c1*p.stages[5].val + p.c2*p.stages[4].val +
		p.c3*p.stages[3].val + p.c4*p.stages[2].val
	p.ck = g
}

func (p *t3Param) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
	p.ck = upto
}

// T3 返回最新一根 K 线的 Tillson T3 均线。
//
// 对应 cinar 的 trend.T3（默认 5 / 0.7）。典型用法 ta.T3(5, 0.7)。
//
// 它是"用六级 EMA 换平滑度"的极致：同周期下比 TEMA 更平滑、假信号更少，
// 代价是拐点更滞后。a 是唯一的调节旋钮 —— 想更快就调小（0.5 以下），
// 想更平滑就调大（0.8 以上）。
//
// 窗口里的第一根就有值（每级 EMA 都拿源值起头），所以头 6·(n-1) 根处于
// 暖机期、数值没有参考意义。
func (t *Ta) T3(n int, volumeFactor float64) (float64, error) {
	if n < 1 || !(volumeFactor > 0) { // !(x > 0) 同时挡掉 0、负数和 NaN
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.t3Param(n, volumeFactor)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) t3Param(n int, a float64) *t3Param {
	for _, p := range t.t3Params {
		if p.n == n && p.a == a {
			return p
		}
	}
	p := newT3Param(n, a)
	t.t3Params = append(t.t3Params, p)
	return p
}
