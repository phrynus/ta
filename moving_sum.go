package main

// movingSumParam 是一个具体 (周期, 价格源) 组合的 MovingSum 运行状态。
//
//	Sum = Σ_n(src)
//
// 对应 cinar 的 trend.MovingSum（默认 Period=1）。
//
// 用滚动和"进出相抵"维护：进一根、出第 g-n 根，每根 O(1)，与 n 无关。
// 代价是浮点累积误差，取舍与 smaParam 一致（见 sma.go 的说明）。
//
// 与 SMA 的关系：MovingSum 就是 SMA 的分子，所以
//
//	sum, _ := ta.MovingSum(20)
//	sma, _ := ta.SMA(20)
//
// 在同参数下满足 sum == sma * 20 —— 但本包为两者各留了一份状态（源不同、
// 用途不同），没有强行共享，因为 MovingSum 允许任意价格源而 SMA 也一样，
// 强行共享只会让查找逻辑变复杂、省下的内存微不足道。
type movingSumParam struct {
	n   int
	src string

	sum winSum

	val float64
	ck  int64
}

func newMovingSumParam(n int, src string) *movingSumParam {
	return &movingSumParam{n: n, src: src, sum: newWinSum(n), ck: -1}
}

func (p *movingSumParam) reset() {
	p.sum.reset()
	p.val = 0
	p.ck = -1
}

func (p *movingSumParam) bar(t *Ta, g int64) {
	p.val = p.sum.push(t.bars[t.slot(g)].price(p.src), g)
	p.ck = g
}

func (p *movingSumParam) advance(t *Ta, upto int64) {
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

// MovingSum 返回最新一根 K 线的 n 期求和。
//
// 对应 cinar 的 trend.MovingSum。典型用法 ta.MovingSum(20) 或
// ta.MovingSum(20, SrcVolume)。
//
// 常见的直接用法是成交量：MovingSum(20, SrcVolume) 就是"20 根累计成交量"，
// 比平均成交量更直观地反映"这一段总共成交了多少"。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n 根时返回的是**部分窗口**的和（不是 0）—— 这是有意的：
// 滚动和天然就是"到目前为止的和"，判断是否完整请自己看窗口长度。
func (t *Ta) MovingSum(n int, src ...string) (float64, error) {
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

	p := t.movingSumParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) movingSumParam(n int, src string) *movingSumParam {
	for _, p := range t.movingSumParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newMovingSumParam(n, src)
	t.movingSumParams = append(t.movingSumParams, p)
	return p
}
