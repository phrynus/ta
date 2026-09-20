package main

import "fmt"

// PivotPointMethod 是枢轴点的计算口径。
//
// 四种口径都来自"上一根 bar 的 H/L/C"（Woodie 额外用当前根的开盘价），
// 区别只在 P 与各条 R/S 的公式。取值与 cinar 的 PivotPointMethod 一致。
type PivotPointMethod uint8

const (
	PivotStandard  PivotPointMethod = iota // P=(H+L+C)/3，四组 R/S
	PivotWoodie                            // P=(H+L+2O)/4，只有 R1-R3/S1-S3
	PivotCamarilla                         // 基于收盘价 ± 1.1·区间/{12,6,4,2}
	PivotFibonacci                         // P ± 0.382/0.618/1.000 · 区间
)

// PivotPointValue 是一根 K 线的枢轴点取值：1 个枢轴 + 4 条阻力 + 4 条支撑。
//
// 部分口径不给满 8 条线（Woodie 与 Fibonacci 只到 R3/S3），未定义的那几条
// 恒为 0 —— 与 cinar 的行为一致（它的结构体字段同样留着零值）。
type PivotPointValue struct {
	P  float64
	R1 float64
	R2 float64
	R3 float64
	R4 float64
	S1 float64
	S2 float64
	S3 float64
	S4 float64
}

func (v PivotPointValue) String() string {
	return fmt.Sprintf("P: %.4f, R1-R4: %.4f/%.4f/%.4f/%.4f, S1-S4: %.4f/%.4f/%.4f/%.4f",
		v.P, v.R1, v.R2, v.R3, v.R4, v.S1, v.S2, v.S3, v.S4)
}

// pivotParam 是一个具体口径的枢轴点运行状态。
//
// 对应 cinar 的 trend.PivotPoint（默认 Standard）。
//
// 它是本包里少见的"需要上一根"的指标：所有公式用的都是**上一根**的 H/L/C，
// 所以第 1 根不输出（与 cinar 的 IdlePeriod=1 一致）。Woodie 口径还要用
// **当前根**的开盘价。
//
// 状态是常数大小：前一根的 H/L/C 直接读 t.bars[slot(g-1)]，不另存字段。
type pivotParam struct {
	method PivotPointMethod

	val PivotPointValue
	ck  int64
}

func (p *pivotParam) reset() {
	p.val = PivotPointValue{}
	p.ck = -1
}

func (p *pivotParam) bar(t *Ta, g int64) {
	if g <= t.base {
		// 窗口最早的一根拿不到前一根，枢轴无从计算（cinar 的第 1 根也不输出）。
		p.val = PivotPointValue{}
		p.ck = g
		return
	}
	prev := &t.bars[t.slot(g-1)]
	cur := &t.bars[t.slot(g)]
	h, l, c := prev.High, prev.Low, prev.Close
	rng := h - l

	var v PivotPointValue
	switch p.method {
	case PivotWoodie:
		v.P = (h + l + 2*cur.Open) / 4
		v.R1, v.S1 = 2*v.P-l, 2*v.P-h
		v.R2, v.S2 = v.P+rng, v.P-rng
		v.R3, v.S3 = h+2*(v.P-l), l-2*(h-v.P)
		// R4 / S4 在该口径下没有定义，留 0。
	case PivotCamarilla:
		v.P = (h + l + c) / 3
		v.R1, v.S1 = c+1.1*rng/12, c-1.1*rng/12
		v.R2, v.S2 = c+1.1*rng/6, c-1.1*rng/6
		v.R3, v.S3 = c+1.1*rng/4, c-1.1*rng/4
		v.R4, v.S4 = c+1.1*rng/2, c-1.1*rng/2
	case PivotFibonacci:
		v.P = (h + l + c) / 3
		v.R1, v.S1 = v.P+0.382*rng, v.P-0.382*rng
		v.R2, v.S2 = v.P+0.618*rng, v.P-0.618*rng
		v.R3, v.S3 = v.P+1.000*rng, v.P-1.000*rng
		// R4 / S4 同样没有定义。
	default: // PivotStandard
		v.P = (h + l + c) / 3
		v.R1, v.S1 = 2*v.P-l, 2*v.P-h
		v.R2, v.S2 = v.P+rng, v.P-rng
		v.R3, v.S3 = h+2*(v.P-l), l-2*(h-v.P)
		v.R4, v.S4 = h+3*(v.P-l), l-3*(h-v.P)
	}
	p.val = v
	p.ck = g
}

func (p *pivotParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
}

// PivotPoint 返回最新一根 K 线的枢轴点（1 个枢轴 + 4 阻力 + 4 支撑）。
//
// 对应 cinar 的 trend.PivotPoint（默认 PivotStandard）。
// 典型用法 ta.PivotPoint(PivotStandard)。
//
// 四种口径的取舍：Standard 最通用；Woodie 因为用当前开盘价，对"今天的开盘
// 跳空"反应更直接；Camarilla 的 R4/S4 离枢轴很近，适合日内快进快出；
// Fibonacci 把枢轴当成区间分割点，适合与斐波那契回撤一起看。
//
// 注意它天然是"隔夜"指标：所有数值都由上一根算出，所以在日线上它就是
// "昨天的 HLC 决定今天的支撑阻力"。
//
// 窗口内不足 2 根时返回零值，不报错。
func (t *Ta) PivotPoint(method PivotPointMethod) (PivotPointValue, error) {
	if method > PivotFibonacci {
		return PivotPointValue{}, errBadParams
	}
	if t.count == 0 {
		return PivotPointValue{}, errNoData
	}

	p := t.pivotParam(method)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) pivotParam(method PivotPointMethod) *pivotParam {
	for _, p := range t.pivotParams {
		if p.method == method {
			return p
		}
	}
	p := &pivotParam{method: method, ck: -1}
	t.pivotParams = append(t.pivotParams, p)
	return p
}
