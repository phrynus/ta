package main

// mlrParam 是一个具体 (周期, 价格源) 组合的 MLR 运行状态。
//
// MLR（Moving Linear Regression）返回窗口回归线在**最新一根**上的拟合值：
//
//	MLR = mean(y) + m · (n-1)/2
//
// 其中 m 是每根向前的斜率（见 winOLS 的说明）。
//
// 对应 cinar 的 trend.Mlr（默认 14，内部就是 MLS 的 Period）。与 MLS 的关系：
// MLS 给系数、MLR 给"回归线当前应该在哪"，所以 MLR 本身就是一条均线 ——
// 一条最小二乘意义下最贴价的均线。
//
// 与 SMA/EMA 的分工：MLR 会把趋势外推到当前根，所以趋势里它比 SMA 贴价得多、
// 拐点也更早；代价是转折处会有过冲。
//
// 状态是 O(n)：一个 winOLS，与 K 线根数无关。
type mlrParam struct {
	n   int
	src string

	ols winOLS

	val float64
	ck  int64
}

func newMLRParam(n int, src string) *mlrParam {
	return &mlrParam{n: n, src: src, ols: newWinOLS(n), ck: -1}
}

func (p *mlrParam) reset() {
	p.ols.reset()
	p.val = 0
	p.ck = -1
}

func (p *mlrParam) bar(t *Ta, g int64) {
	p.ols.push(t.bars[t.slot(g)].price(p.src), g)
	if !p.ols.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.val = p.ols.fit()
	p.ck = g
}

func (p *mlrParam) advance(t *Ta, upto int64) {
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

// MLR 返回最新一根 K 线的移动线性回归拟合值。
//
// 对应 cinar 的 trend.Mlr（默认 14）。典型用法 ta.MLR(14)。
//
// 它可以直接当均线用（做金叉/死叉、当趋势过滤），也可以与价格比：
// 价格持续在 MLR 之上说明回归趋势向上。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n 根时返回 0，不报错。
func (t *Ta) MLR(n int, src ...string) (float64, error) {
	if n < 2 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.mlrParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) mlrParam(n int, src string) *mlrParam {
	for _, p := range t.mlrParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newMLRParam(n, src)
	t.mlrParams = append(t.mlrParams, p)
	return p
}
