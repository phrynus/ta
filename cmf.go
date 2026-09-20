package main

// cmfParam 是一个具体周期 n 的 CMF 运行状态。
//
// CMF（Chaikin Money Flow，蔡金资金流）是资金流成交量在最近 n 根里的
// **占比**，把 AD 的绝对值变成了有界量：
//
//	CMF = Σ_n(MFV) / Σ_n(Volume)
//
// 分子分母都是窗口和，各用一个 winSum 维护（进出相抵，每根 O(1)）：
// 状态是 O(n)（n=20 时 320 B），与 K 线根数无关。窗口量，会随窗口滑动而改变。
//
// 窗口成交量和为 0 时取 0（中性），不是 NaN —— 与 cinar 的 SafeDivide 兜底一致。
type cmfParam struct {
	n int

	mfv winSum // Σ MFV
	vol winSum // Σ Volume

	val float64
	ck  int64
}

func newCMFParam(n int) *cmfParam {
	return &cmfParam{n: n, mfv: newWinSum(n), vol: newWinSum(n), ck: -1}
}

func (p *cmfParam) reset() {
	p.mfv.reset()
	p.vol.reset()
	p.val = 0
	p.ck = -1
}

func (p *cmfParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.mfv.push(mfmOf(k)*k.Volume, g)
	volSum := p.vol.push(k.Volume, g)

	if volSum == 0 {
		p.val = 0
	} else {
		p.val = p.mfv.sum / volSum
	}
	p.ck = g
}

func (p *cmfParam) advance(t *Ta, upto int64) {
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

// CMF 返回最新一根 K 线的蔡金资金流，取值约在 [-1, 1]（正为资金流入）。
//
// 对应 cinar 的 volume.Cmf（默认 20）。典型用法 ta.CMF(20)。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做常数次运算，全程零分配。
//
// 窗口内不足 n 根时两个窗口和都还没攒满，返回的是**部分窗口**的比值（不是 0），
// 因为分子分母同窗，比值本身是自洽的；要判断是否已经进入完整窗口，看窗口长度是否 >= n。
func (t *Ta) CMF(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.cmfParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) cmfParam(n int) *cmfParam {
	for _, p := range t.cmfParams {
		if p.n == n {
			return p
		}
	}
	p := newCMFParam(n)
	t.cmfParams = append(t.cmfParams, p)
	return p
}
