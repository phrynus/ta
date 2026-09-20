package main

import "fmt"

// KSTValue 是一根 K 线的 Know Sure Thing 取值。
type KSTValue struct {
	KST    float64 // 四条 RCMA 的加权和
	Signal float64 // KST 的 signalPeriod 周期 SMA
}

func (v KSTValue) String() string {
	return fmt.Sprintf("kst: %.4f, signal: %.4f", v.KST, v.Signal)
}

// kstLeg 是 KST 的一条支路：ROC(roc) 之后接 SMA(sma)。
type kstLeg struct {
	roc  int
	sma  int
	ring winRing // 存历史收盘，用于取 roc 根之前的价
	sum  winSum  // Σ ROC
}

// kstParam 是一个具体参数组合的 Know Sure Thing 运行状态。
//
//	RCMA_i = SMA_si( ROC_ri(Close) )
//	KST    = 1·RCMA_1 + 2·RCMA_2 + 3·RCMA_3 + 4·RCMA_4
//	Signal = SMA_signal(KST)
//
// 对应 cinar 的 trend.Kst（默认 ROC 周期 10/15/20/30、SMA 周期 10/10/10/15、
// 信号周期 9）。权重 1/2/3/4 是 Pring 定下的，照抄。
//
// 与经典 KST 的一处量纲差别：cinar 的 Roc 返回**比率**（不乘 100），所以本包
// 的 KST 数值比用百分比 ROC 的经典实现小两个数量级 —— 但零轴穿越与信号线
// 交叉的位置完全一致。
//
// 状态是 O(Σ(roc + sma) + signal)，默认参数下约 700 B，与 K 线根数无关。
type kstParam struct {
	r1, r2, r3, r4 int
	s1, s2, s3, s4 int
	signal         int

	legs   [4]kstLeg
	sigSum winSum // Σ KST

	val KSTValue
	ck  int64
}

func newKSTParam(r1, r2, r3, r4, s1, s2, s3, s4, signal int) *kstParam {
	p := &kstParam{
		r1: r1, r2: r2, r3: r3, r4: r4,
		s1: s1, s2: s2, s3: s3, s4: s4,
		signal: signal,
		sigSum: newWinSum(signal),
		ck:     -1,
	}
	rocs := [4]int{r1, r2, r3, r4}
	smas := [4]int{s1, s2, s3, s4}
	for i := 0; i < 4; i++ {
		p.legs[i] = kstLeg{
			roc:  rocs[i],
			sma:  smas[i],
			ring: newWinRing(rocs[i] + 1),
			sum:  newWinSum(smas[i]),
		}
	}
	return p
}

func (p *kstParam) reset() {
	for i := range p.legs {
		p.legs[i].ring.reset()
		p.legs[i].sum.reset()
	}
	p.sigSum.reset()
	p.val = KSTValue{}
	p.ck = -1
}

func (p *kstParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	// 第一遍：每条支路算 ROC 并推进自己的 SMA 窗口。
	//
	// 支路自己的 ring 没满时 push 进去的是 0，看似会污染窗口和 —— 但不会：
	// 只有当**所有**支路的 sum 都攒满时才输出，而最后攒满的是最长的那条，
	// 到那时这些 0 早就滑出各自的窗口了（与 Pring 特殊 K 同一套推理）。
	for i := range p.legs {
		l := &p.legs[i]
		rocVal := 0.0
		if l.ring.ready() {
			if base := l.ring.at(g, l.roc); base != 0 {
				rocVal = (close - base) / base
			}
		}
		l.ring.push(close, g)
		l.sum.push(rocVal, g)
	}

	// 第二遍：全部就绪才按 1/2/3/4 加权合成。
	kst := 0.0
	for i := range p.legs {
		l := &p.legs[i]
		if !l.sum.ready() {
			p.val = KSTValue{}
			p.ck = g
			return
		}
		kst += float64(i+1) * l.sum.mean()
	}

	sigSum := p.sigSum.push(kst, g)
	sig := 0.0
	if p.sigSum.ready() {
		sig = sigSum / float64(p.signal)
	}
	p.val = KSTValue{KST: kst, Signal: sig}
	p.ck = g
}

func (p *kstParam) advance(t *Ta, upto int64) {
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

// KST 返回最新一根 K 线的 Know Sure Thing 与它的信号线。
//
// 对应 cinar 的 trend.Kst（默认 10/15/20/30 + 10/10/10/15 + 9）。
// 典型用法 ta.KST(10, 15, 20, 30, 10, 10, 10, 15, 9)。
//
// Pring 的设计意图是把四个时间尺度的 ROC 加权合成一条"长期动量曲线"，
// 所以它非常适合抓大级别转折：KST 上穿信号线看多，下穿看空；零轴穿越确认
// 长期趋势方向。四个 ROC 周期越分散，曲线越平滑、暖机越长。
//
// 窗口内不足 max(roc+sma)+signal 根时两条线不完整（未攒满的窗口记 0），不报错。
func (t *Ta) KST(r1, r2, r3, r4, s1, s2, s3, s4, signal int) (KSTValue, error) {
	if r1 < 1 || r2 < 1 || r3 < 1 || r4 < 1 ||
		s1 < 1 || s2 < 1 || s3 < 1 || s4 < 1 || signal < 1 {
		return KSTValue{}, errBadParams
	}
	if t.count == 0 {
		return KSTValue{}, errNoData
	}

	p := t.kstParam(r1, r2, r3, r4, s1, s2, s3, s4, signal)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) kstParam(r1, r2, r3, r4, s1, s2, s3, s4, signal int) *kstParam {
	for _, p := range t.kstParams {
		if p.r1 == r1 && p.r2 == r2 && p.r3 == r3 && p.r4 == r4 &&
			p.s1 == s1 && p.s2 == s2 && p.s3 == s3 && p.s4 == s4 && p.signal == signal {
			return p
		}
	}
	p := newKSTParam(r1, r2, r3, r4, s1, s2, s3, s4, signal)
	t.kstParams = append(t.kstParams, p)
	return p
}
