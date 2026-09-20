package main

// rviFIRPeriod 与 rviFIRSum 是四阶对称 FIR 的长度与权重和。
//
// 权重是 1/2/2/1、除以 6，最新一根权重 1。与 cinar 的 RviFirPeriod=4、
// RviFirSum=6 一致。
const (
	rviFIRPeriod = 4
	rviFIRSum    = 6
)

// rviParam 是一个具体 (周期, 信号周期) 组合的相对活力指标运行状态。
//
// RVI（Relative Vigor Index，相对活力）的核心是"收盘相对开盘的强度"：
// 上涨行情里收盘总在开盘之上，所以 (C-O) 平均而言大于 0，除以振幅 (H-L) 之后
// 得到一条被归一化的活力曲线。
//
//	FIR(v)_i = (1·v_i + 2·v_{i-1} + 2·v_{i-2} + 1·v_{i-3}) / 6      ← 四阶对称 FIR
//	RVI      = SMA_n(FIR(C-O)) / SMA_n(FIR(H-L))
//	Signal   = SMA_signal(RVI)
//
// 对应 cinar 的 momentum.Rvi（默认 10 / 4）。
//
// 状态是 O(n + signal)：两个 4 槽 winRing 存 FIR 的输入、两个 n 槽 winSum 存
// FIR 的输出、一个 signal 槽 winSum 存 RVI 序列。
type rviParam struct {
	n, signal int

	numRing winRing // 存 (Close - Open)
	denRing winRing // 存 (High - Low)
	numSum  winSum  // Σ FIR(C-O)
	denSum  winSum  // Σ FIR(H-L)
	sigSum  winSum  // Σ RVI

	// 复用 StochValue 的两线形状：K = RVI、D = Signal。
	val StochValue
	ck  int64
}

func newRVIParam(n, signal int) *rviParam {
	return &rviParam{
		n:       n,
		signal:  signal,
		numRing: newWinRing(rviFIRPeriod),
		denRing: newWinRing(rviFIRPeriod),
		numSum:  newWinSum(n),
		denSum:  newWinSum(n),
		sigSum:  newWinSum(signal),
		ck:      -1,
	}
}

func (p *rviParam) reset() {
	p.numRing.reset()
	p.denRing.reset()
	p.numSum.reset()
	p.denSum.reset()
	p.sigSum.reset()
	p.val = StochValue{}
	p.ck = -1
}

// fir 返回四阶对称 FIR 的输出：权重 1/2/2/1，最新一根权重 1。
func (p *rviParam) fir(r *winRing, v float64, g int64) float64 {
	r.push(v, g)
	if !r.ready() {
		return 0
	}
	return (1*r.at(g, 0) + 2*r.at(g, 1) + 2*r.at(g, 2) + 1*r.at(g, 3)) / rviFIRSum
}

func (p *rviParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]

	// FIR 窗口没攒满之前不往窗口和里写值（cinar 把前 3 个 FIR 结果丢弃）。
	if !p.numRing.ready() {
		p.fir(&p.numRing, k.Close-k.Open, g)
		p.fir(&p.denRing, k.High-k.Low, g)
		p.val = StochValue{}
		p.ck = g
		return
	}
	numSum := p.numSum.push(p.fir(&p.numRing, k.Close-k.Open, g), g)
	denSum := p.denSum.push(p.fir(&p.denRing, k.High-k.Low, g), g)

	rvi := 0.0
	if p.numSum.ready() && denSum != 0 {
		rvi = numSum / denSum
	}
	sigSum := p.sigSum.push(rvi, g)
	sig := 0.0
	if p.sigSum.ready() {
		sig = sigSum / float64(p.signal)
	}
	p.val = StochValue{K: rvi, D: sig}
	p.ck = g
}

func (p *rviParam) advance(t *Ta, upto int64) {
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

// RVI 返回最新一根 K 线的相对活力指标 RVI 与它的信号线。
//
// 对应 cinar 的 momentum.Rvi（默认 10 / 4）。典型用法 ta.RVI(10, 4)。
//
// 返回值的 K 字段是 RVI、D 字段是信号线（复用 StochValue 的两线形状）。
// RVI 与 Signal 的交叉是主要用法：RVI 上穿信号线看多、下穿看空。
//
// 与 RSI 的分工：RSI 只看收盘价的变化，RVI 看的是"收盘相对开盘"的强度，
// 所以同一根 K 线的实体方向（阳线/阴线）会直接影响它 —— 对日内反转更敏感。
//
// 窗口内不足 4+n+signal-2 根时两条线不完整（未攒满的窗口记 0），不报错。
func (t *Ta) RVI(n, signal int) (StochValue, error) {
	if n < 1 || signal < 1 {
		return StochValue{}, errBadParams
	}
	if t.count == 0 {
		return StochValue{}, errNoData
	}

	p := t.rviParam(n, signal)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) rviParam(n, signal int) *rviParam {
	for _, p := range t.rviParams {
		if p.n == n && p.signal == signal {
			return p
		}
	}
	p := newRVIParam(n, signal)
	t.rviParams = append(t.rviParams, p)
	return p
}
