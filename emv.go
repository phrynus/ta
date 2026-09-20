package main

// emvParam 是一个具体周期 n 的 EMV 运行状态。
//
// EMV（Ease of Movement，简易波动指标）衡量"价格移动得有多轻松"：位移相同
// 时成交量越小、区间越窄，就越"轻松"，值越大。
//
//	mid_i      = (High_i + Low_i) / 2
//	位移        = mid_i - mid_{i-1}
//	箱体比      = (Volume_i / 1e8) / (High_i - Low_i)
//	EMV(1)_i   = 位移 / 箱体比
//	EMV        = SMA_n(EMV(1))            ← 对上面这个逐根量做 n 期算术平均
//
// 缩放常量 1e8 是 cinar 写死在函数里的（不可配置），照抄以保持量级一致。
//
// 状态是 O(n)：一个 n 槽的 winSum（对派生序列 EMV(1) 求窗口和）加前一根的中间价，
// n=14 时约 130 B，与 K 线根数无关。
type emvParam struct {
	n int

	sum winSum // Σ EMV(1)

	prevMid float64
	hasPrev bool

	val float64
	ck  int64
}

func newEMVParam(n int) *emvParam {
	return &emvParam{n: n, sum: newWinSum(n), ck: -1}
}

func (p *emvParam) reset() {
	p.sum.reset()
	p.prevMid = 0
	p.hasPrev = false
	p.val = 0
	p.ck = -1
}

func (p *emvParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	mid := (k.High + k.Low) * 0.5

	if !p.hasPrev {
		// 窗口最早的一根拿不到前一根的中间价，位移无从定义：跳过这一根，
		// 于是 EMV 的第一个取值出现在第 n+1 根上（与 cinar 的
		// DistanceMoved = Change(mid, 1) 丢掉首根一致）。
		p.prevMid, p.hasPrev = mid, true
		p.ck = g
		return
	}

	// 箱体比：成交量按 1e8 缩放后除以当根区间。区间为 0 或成交量为 0 时
	// 箱体比为 0 或 ±Inf，两种都记 0（cinar 不做保护，会让 Inf 传进窗口和）。
	box := 0.0
	if hiLo := k.High - k.Low; hiLo != 0 && k.Volume != 0 {
		box = (k.Volume / 1e8) / hiLo
	}
	one := 0.0
	if box != 0 {
		one = (mid - p.prevMid) / box
	}
	p.prevMid = mid

	sum := p.sum.push(one, g)
	if p.sum.ready() {
		p.val = sum / float64(p.n)
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *emvParam) advance(t *Ta, upto int64) {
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

// EMV 返回最新一根 K 线的简易波动指标。
//
// 对应 cinar 的 volume.Emv（默认 14）。典型用法 ta.EMV(14)。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 只对新增的根做常数次运算，全程零分配。
//
// 窗口内不足 n+1 根时返回 0 且不报错（和 SMA 未满窗记 0 一致）。
func (t *Ta) EMV(n int) (float64, error) {
	if n < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.emvParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) emvParam(n int) *emvParam {
	for _, p := range t.emvParams {
		if p.n == n {
			return p
		}
	}
	p := newEMVParam(n)
	t.emvParams = append(t.emvParams, p)
	return p
}
