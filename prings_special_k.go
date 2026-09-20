package main

// pringsSpec 是 Pring 特殊 K 的 12 条支路：各自的 ROC 周期、随后的 SMA 周期、
// 以及合成时的权重。
//
// 权重按 1/2/3/4 循环三组（对应"短期/中期/长期"三组各四条），与 cinar 的
// PringsSpecialK 一致。ROC 保持**分数**形式（不乘 100），所以量纲比经典
// Pring's Special K 小两个数量级 —— 这也是 cinar 的口径。
var pringsSpec = [12]struct {
	roc, sma, weight int
}{
	{10, 10, 1}, {15, 10, 2}, {20, 10, 3}, {30, 15, 4},
	{40, 50, 1}, {65, 65, 2}, {75, 75, 3}, {100, 100, 4},
	{195, 130, 1}, {265, 130, 2}, {390, 130, 3}, {530, 195, 4},
}

// pringsLeg 是 Pring 特殊 K 的一条支路：ROC(roc) 之后接 SMA(sma)。
type pringsLeg struct {
	roc    int
	weight int
	ring   winRing // 存历史收盘，用于取 roc 根之前的价
	sum    winSum  // Σ ROC
}

// pringsParam 是 Pring 特殊 K 的运行状态（参数固定，所以没有参数组合键）。
//
//	K = Σ_i weight_i · SMA_i( ROC_i(Close) )
//
// 对应 cinar 的 momentum.PringsSpecialK（无构造参数，12 条支路的周期与权重都写死）。
// 它是"多周期 ROC 的加权和"，设计目的是同时捕捉短、中、长期动量的共振。
//
// 状态是本包单个指标里最重的：12 个 winRing（合计 1747 个槽）加 12 个 winSum
// （合计 920 个槽），约 21 KB。这是指标定义本身决定的（最长的一条要看 530 根
// 之前的收盘），与 K 线根数无关。
//
// 暖机期也最长：最长支路要 roc + sma - 1 = 530 + 195 - 1 = 724 根。
type pringsParam struct {
	legs [12]pringsLeg

	val float64
	ck  int64
}

func newPringsParam() *pringsParam {
	p := &pringsParam{ck: -1}
	for i, spec := range pringsSpec {
		p.legs[i] = pringsLeg{
			roc:    spec.roc,
			weight: spec.weight,
			ring:   newWinRing(spec.roc + 1),
			sum:    newWinSum(spec.sma),
		}
	}
	return p
}

func (p *pringsParam) reset() {
	for i := range p.legs {
		p.legs[i].ring.reset()
		p.legs[i].sum.reset()
	}
	p.val = 0
	p.ck = -1
}

func (p *pringsParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	// 第一遍：每条支路算自己的 ROC 并推进 SMA 窗口。
	//
	// 支路自己的 ring 没满时 push 进去的是 0，看似会污染窗口和 —— 但不会：
	// 只有当**所有**支路的 sum 都攒满时才输出，而最后攒满的是最长的那条
	// （530+195），到那时这些 0 早就滑出各自的窗口了。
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

	// 第二遍：全部就绪才加权合成，否则记 0。
	var total float64
	for i := range p.legs {
		l := &p.legs[i]
		if !l.sum.ready() {
			p.val = 0
			p.ck = g
			return
		}
		total += float64(l.weight) * l.sum.mean()
	}
	p.val = total
	p.ck = g
}

func (p *pringsParam) advance(t *Ta, upto int64) {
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

// PringsSpecialK 返回最新一根 K 线的 Pring 特殊 K。
//
// 对应 cinar 的 momentum.PringsSpecialK。**没有参数**：12 条支路的 ROC/SMA
// 周期与权重都是指标定义的一部分（见 pringsSpec），cinar 也没有开放成构造参数。
//
// 零轴上穿表示多个时间尺度的动量同时转正，是它最典型的用法；因为混合了 10 到
// 530 根共 12 个尺度，它极其平滑，代价是暖机期长达 724 根 —— 窗口容量
// （New(max) 里的 max）至少要到这个量级才谈得上"算得出来"。
//
// 窗口内不足 724 根时返回 0，不报错。
func (t *Ta) PringsSpecialK() (float64, error) {
	if t.count == 0 {
		return 0, errNoData
	}
	if t.prings.ck < t.g {
		t.prings.advance(t, t.g)
	}
	return t.prings.val, nil
}
