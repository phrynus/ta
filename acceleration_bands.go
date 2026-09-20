package main

// accelParam 是一个具体周期 n 的加速带运行状态。
//
//	k      = (High - Low) / (High + Low)
//	Upper  = SMA_n(High · (1 + 4k))
//	Middle = SMA_n(Close)
//	Lower  = SMA_n(Low  · (1 - 4k))
//
// 对应 cinar 的 volatility.AccelerationBands（默认 20）。
//
// 两处照抄 cinar 的细节：倍数 **4 是公式里的固定常数**（不是参数，不能调），
// 中轨是 **SMA(Close)** 而不是 (H+L)/2。
//
// 与布林带的分工：布林带用标准差描述波动，加速带用"当根的相对振幅 k"——
// 所以波动放大时上下轨会同时外扩，且外扩幅度直接跟当根的区间宽度挂钩，
// 对单根大阳/大阴的反应比布林带更快。
//
// 三个窗口各一份 winSum（源值都是派生序列），每根 O(1)，状态 O(n)。
type accelParam struct {
	n int

	up  winSum
	mid winSum
	lo  winSum

	val BandsValue
	ck  int64
}

func newAccelParam(n int) *accelParam {
	return &accelParam{
		n:   n,
		up:  newWinSum(n),
		mid: newWinSum(n),
		lo:  newWinSum(n),
		ck:  -1,
	}
}

func (p *accelParam) reset() {
	p.up.reset()
	p.mid.reset()
	p.lo.reset()
	p.val = BandsValue{}
	p.ck = -1
}

func (p *accelParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	// H+L 为 0（理论上只有全零行情）时 k 记 0，避免除零。
	ratio := 0.0
	if sum := k.High + k.Low; sum != 0 {
		ratio = (k.High - k.Low) / sum
	}
	up := p.up.push(k.High*(1+4*ratio), g)
	mid := p.mid.push(k.Close, g)
	lo := p.lo.push(k.Low*(1-4*ratio), g)

	if !p.up.ready() {
		p.val = BandsValue{}
		p.ck = g
		return
	}
	nf := float64(p.n)
	p.val = BandsValue{Upper: up / nf, Middle: mid / nf, Lower: lo / nf}
	p.ck = g
}

func (p *accelParam) advance(t *Ta, upto int64) {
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

// AccelerationBands 返回最新一根 K 线的加速带三条线。
//
// 对应 cinar 的 volatility.AccelerationBands（默认 20）。典型用法
// ta.AccelerationBands(20)。
//
// 窗口内不足 n 根时三条线都是 0，不报错。
func (t *Ta) AccelerationBands(n int) (BandsValue, error) {
	if n < 1 {
		return BandsValue{}, errBadParams
	}
	if t.count == 0 {
		return BandsValue{}, errNoData
	}

	p := t.accelParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) accelParam(n int) *accelParam {
	for _, p := range t.accelParams {
		if p.n == n {
			return p
		}
	}
	p := newAccelParam(n)
	t.accelParams = append(t.accelParams, p)
	return p
}
