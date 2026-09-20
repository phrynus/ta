package main

import "fmt"

// MLSValue 是一根 K 线的移动最小二乘回归参数。
//
// M / B 是把自变量写成"窗口内序号 1..n"时 y = M·x + B 的两个系数。
// 若想用"距最新根的偏移"作自变量，直接用 MLR（拟合值）或 M 的相反数（斜率）。
type MLSValue struct {
	M float64 // 斜率（每根向前）
	B float64 // 截距
}

func (v MLSValue) String() string {
	return fmt.Sprintf("m: %.6f, b: %.4f", v.M, v.B)
}

// mlsParam 是一个具体 (周期, 价格源) 组合的 MLS 运行状态。
//
// 对窗口内的收盘价做一元线性回归 y = m·x + b（x 是窗口内序号），返回 (m, b)。
//
// 对应 cinar 的 trend.Mls（默认 14）。它是 MLR / CFO / PO 的共同底座。
//
// 状态是 O(n)：一个 winOLS（环 + 两个滚动和），n=14 时约 160 B。
// 每根 O(1) —— 这是 winOLS 用"距最新根的偏移"作自变量换来的（见 ols.go 的推导）。
type mlsParam struct {
	n   int
	src string

	ols winOLS

	val MLSValue
	ck  int64
}

func newMLSParam(n int, src string) *mlsParam {
	return &mlsParam{n: n, src: src, ols: newWinOLS(n), ck: -1}
}

func (p *mlsParam) reset() {
	p.ols.reset()
	p.val = MLSValue{}
	p.ck = -1
}

func (p *mlsParam) bar(t *Ta, g int64) {
	p.ols.push(t.bars[t.slot(g)].price(p.src), g)
	if !p.ols.ready() {
		p.val = MLSValue{}
		p.ck = g
		return
	}
	p.val = MLSValue{M: p.ols.slope(), B: p.ols.intercept()}
	p.ck = g
}

func (p *mlsParam) advance(t *Ta, upto int64) {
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

// MLS 返回最新一根 K 线的移动最小二乘回归参数（斜率与截距）。
//
// 对应 cinar 的 trend.Mls（默认 14）。典型用法 ta.MLS(14)。
//
// 斜率是"每根平均涨跌多少"的趋势强度：符号定方向、绝对值定速度。
// 与差分类指标（如 ROC）的差别：回归斜率用上了窗口里所有点，所以对单根
// 异常值更稳健。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n 根时返回零值，不报错。
func (t *Ta) MLS(n int, src ...string) (MLSValue, error) {
	if n < 2 {
		return MLSValue{}, errBadParams
	}
	if t.count == 0 {
		return MLSValue{}, errNoData
	}
	source := SrcClose
	if len(src) > 0 && src[0] != "" {
		source = src[0]
	}

	p := t.mlsParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) mlsParam(n int, src string) *mlsParam {
	for _, p := range t.mlsParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newMLSParam(n, src)
	t.mlsParams = append(t.mlsParams, p)
	return p
}
