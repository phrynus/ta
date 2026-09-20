package main

// keltnerParam 是一个具体 (周期, 倍数) 组合的 Keltner 通道运行状态。
//
//	Middle = EMA_n(Close)
//	Upper  = Middle + mult·ATR_n
//	Lower  = Middle - mult·ATR_n
//
// 对应 cinar 的 volatility.KeltnerChannel（默认 20，倍数**硬编码 2**、
// 不可通过构造器调整；本包把它开放成参数）。中轨是 **EMA**（不是 SMA），
// 这一点与布林带正相反。
//
// 复用：ema 腿指向 t.emaParams 里 EMA(n, close) 那个共享实例，atr 腿指向
// t.atrParams 里 ATR(n) 那个共享实例 —— 于是
//
//	k, _ := ta.KeltnerChannel(20, 2)
//	e, _ := ta.EMA(20)
//	a, _ := ta.ATR(20)
//
// 三条路径共用同一份平滑与同一份 TR 递推，都不重复计算。
//
// 状态是常数大小（两条腿 + 配置），与 K 线根数无关。
type keltnerParam struct {
	n    int
	mult float64

	ema emaLeg
	atr atrLeg

	val BandsValue
	ck  int64
}

func newKeltnerParam(t *Ta, n int, mult float64) *keltnerParam {
	p := &keltnerParam{
		n:    n,
		mult: mult,
		ema:  newEMALeg(t, n, SrcClose),
		atr:  newATRLeg(t, n),
		ck:   -1,
	}
	p.reset()
	return p
}

func (p *keltnerParam) reset() {
	p.ema.reset()
	p.atr.reset()
	p.val = BandsValue{}
	p.ck = -1
}

func (p *keltnerParam) bar(t *Ta, g int64) {
	mid := p.ema.val()
	if !p.atr.ready() {
		// ATR 未就绪：只给中轨（EMA 从第一根起就有值），上下轨记 0。
		p.val = BandsValue{Middle: mid}
		return
	}
	a := p.mult * p.atr.val()
	p.val = BandsValue{Upper: mid + a, Middle: mid, Lower: mid - a}
}

func (p *keltnerParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	p.ema.prepare(start)
	p.atr.prepare(start)

	for g := start; g <= upto; g++ {
		p.ema.drive(t.bars[t.slot(g)].Close, g)
		p.atr.drive(t, g)
		p.bar(t, g)
	}
	p.ck = upto
}

// KeltnerChannel 返回最新一根 K 线的 Keltner 通道三条线。
//
// 对应 cinar 的 volatility.KeltnerChannel（默认 20，倍数固定 2）。
// 典型用法 ta.KeltnerChannel(20, 2)。
//
// 与布林带的分工：布林带的带宽来自收盘价标准差，对跳空不敏感；Keltner 的带宽
// 来自 ATR，把跳空算进去，所以趋势市里更贴价、通道更宽。很多"挤压"策略会把
// 两者叠起来看（布林带在 Keltner 之内 = 真正的低波动）。
//
// 复用 EMA(n) 与 ATR(n) 的共享状态（见 keltnerParam 的说明）。
// 窗口内不足 n 根时中轨是部分窗口的 EMA、上下轨为 0，不报错。
func (t *Ta) KeltnerChannel(n int, mult float64) (BandsValue, error) {
	if n < 1 || !(mult > 0) {
		return BandsValue{}, errBadParams
	}
	if t.count == 0 {
		return BandsValue{}, errNoData
	}

	p := t.keltnerParam(n, mult)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) keltnerParam(n int, mult float64) *keltnerParam {
	for _, p := range t.keltnerParams {
		if p.n == n && p.mult == mult {
			return p
		}
	}
	p := newKeltnerParam(t, n, mult)
	t.keltnerParams = append(t.keltnerParams, p)
	return p
}
