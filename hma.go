package main

import "math"

// hmaParam 是一个具体周期 n 的 HMA 运行状态。
//
//	p1 = round(n/2)          p2 = n          p3 = round(sqrt(n))
//	W1 = WMA_p1(Close)
//	W2 = WMA_p2(Close)
//	HMA = WMA_p3( 2·W1 - W2 )
//
// 对应 cinar 的 trend.Hma（默认 20）。Hull 的设计思路：先用"半个周期的 WMA"
// 减去"整个周期的 WMA"，把滞后消掉一大半，再对这条差值做一次短 WMA 平滑掉
// 由此引入的锯齿。
//
// 两处照抄 cinar 的细节：n/2 与 sqrt(n) 都走 **math.Round**（不是截断），
// 所以奇数周期时比截断实现多一个样本长度 —— cinar 的源码注释明确承认这一点，
// 跨平台比对会有小差异。
//
// 状态是 O(n)：两个共享的 wmaParam（WMA 本身就是 O(n) 的环）加一个
// wmaSeries 做外层平滑。
type hmaParam struct {
	n, p1, p3 int

	w1 *wmaParam // WMA(n/2)，与 Ta.WMA 共享
	w2 *wmaParam // WMA(n)，与 Ta.WMA 共享
	w3 wmaSeries // 作用在派生序列上，私有

	val float64
	ck  int64
}

func newHMAParam(t *Ta, n int) *hmaParam {
	p1 := int(math.Round(float64(n) / 2))
	if p1 < 1 {
		p1 = 1
	}
	p3 := int(math.Round(math.Sqrt(float64(n))))
	if p3 < 1 {
		p3 = 1
	}
	return &hmaParam{
		n:  n,
		p1: p1,
		p3: p3,
		w1: t.wmaParam(p1, SrcClose),
		w2: t.wmaParam(n, SrcClose),
		w3: newWMASeries(p3),
		ck: -1,
	}
}

func (p *hmaParam) reset() {
	// w1 / w2 是共享状态，由 Ta.ResetIndicators 里 wmaParams 那一轮统一清零；
	// 这里只清自己的派生序列。
	p.w3.reset()
	p.val = 0
	p.ck = -1
}

func (p *hmaParam) bar(t *Ta, g int64) {
	diff := 2*p.w1.val - p.w2.val
	p.val = p.w3.push(diff, g)
}

func (p *hmaParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	if p.ck >= 0 && start > p.ck+1 {
		p.w3.reset()
	}
	for g := start; g <= upto; g++ {
		if p.w1.ck < g {
			p.w1.advance(t, g)
		}
		if p.w2.ck < g {
			p.w2.advance(t, g)
		}
		p.bar(t, g)
	}
	p.ck = upto
}

// HMA 返回最新一根 K 线的 Hull 移动平均。
//
// 对应 cinar 的 trend.Hma（默认 20）。典型用法 ta.HMA(20)。
//
// 它是所有均线里"平滑度 / 滞后"权衡最好的一档：比同周期 EMA 更贴价，
// 又比 DEMA 更少假信号，代价是方向切换时会有短暂的"台阶"。常被当趋势过滤
// 或快线用。
//
// 复用 WMA(n/2) 与 WMA(n) 的共享状态。
// 窗口内不足 n + round(sqrt(n)) 根时返回 0（未攒满的窗口记 0），不报错。
func (t *Ta) HMA(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.hmaParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) hmaParam(n int) *hmaParam {
	for _, p := range t.hmaParams {
		if p.n == n {
			return p
		}
	}
	p := newHMAParam(t, n)
	t.hmaParams = append(t.hmaParams, p)
	return p
}
