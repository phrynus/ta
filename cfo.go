package main

// cfoParam 是一个具体周期 n 的 Chande 预测摆动运行状态。
//
//	Forecast = MLR_n(Close) 在**当前一根**上的拟合值
//	CFO      = (Close - Forecast) / Close · 100
//
// 对应 cinar 的 trend.Cfo（默认 14）。
//
// 与教科书版本的**关键差别**（照抄 cinar）：教科书 CFO 用 TSF（时间序列预测）
// 把回归线**向前投影** period/2+1 根再比较，而 cinar 用的是**同期拟合残差** ——
// 也就是"当前收盘价偏离它所在窗口回归线多少"。所以这里的数值绝对值很小
// （是残差相对价格的百分比），不要拿它和别处的 CFO 直接比。
//
// 状态是 O(n)：一个 winOLS，n=14 时约 120 B。
type cfoParam struct {
	n int

	ols winOLS

	val float64
	ck  int64
}

func newCFOParam(n int) *cfoParam {
	return &cfoParam{n: n, ols: newWinOLS(n), ck: -1}
}

func (p *cfoParam) reset() {
	p.ols.reset()
	p.val = 0
	p.ck = -1
}

func (p *cfoParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close
	p.ols.push(close, g)

	if !p.ols.ready() {
		p.val = 0
		p.ck = g
		return
	}
	if close != 0 {
		p.val = (close - p.ols.fit()) / close * 100
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *cfoParam) advance(t *Ta, upto int64) {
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

// CFO 返回最新一根 K 线的 Chande 预测摆动（同期拟合残差口径）。
//
// 对应 cinar 的 trend.Cfo（默认 14）。典型用法 ta.CFO(14)。
//
// 它衡量的是"价格相对自己窗口内趋势线的偏离程度"：持续为正说明价格一直在
// 回归线之上（强），穿越 0 轴说明偏离方向反转。因为用的是残差而不是投影，
// 它对拐点非常敏感，噪声也大。
//
// 窗口内不足 n 根时返回 0，不报错。
func (t *Ta) CFO(n int) (float64, error) {
	if n < 2 { // 回归至少需要 2 个点，分母才不退化
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.cfoParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) cfoParam(n int) *cfoParam {
	for _, p := range t.cfoParams {
		if p.n == n {
			return p
		}
	}
	p := newCFOParam(n)
	t.cfoParams = append(t.cfoParams, p)
	return p
}
