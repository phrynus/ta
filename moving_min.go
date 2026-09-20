package main

// movingMinParam 是一个具体 (周期, 价格源) 组合的 MovingMin 运行状态。
//
//	Min = min_n(src)
//
// 对应 cinar 的 trend.MovingMin。
//
// 与 MovingMax 完全同构（同一套 winExt，只取极小值），两者的存在理由是
// 很多策略要"窗口最高 + 窗口最低"配对使用；这里分开成两个指标是为了让
// 调用方按需取，而不是每次都拿一对。
//
// 每根扫一遍 n 个槽：O(n)、零分配，状态 O(n)，与 K 线根数无关。
type movingMinParam struct {
	n   int
	src string

	ext winExt

	val float64
	ck  int64
}

func newMovingMinParam(n int, src string) *movingMinParam {
	return &movingMinParam{n: n, src: src, ext: newWinExt(n), ck: -1}
}

func (p *movingMinParam) reset() {
	p.ext.reset()
	p.val = 0
	p.ck = -1
}

func (p *movingMinParam) bar(t *Ta, g int64) {
	p.ext.push(t.bars[t.slot(g)].price(p.src), g)
	if v, ok := p.ext.min(); ok {
		p.val = v
	} else {
		p.val = 0
	}
	p.ck = g
}

func (p *movingMinParam) advance(t *Ta, upto int64) {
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

// MovingMin 返回最新一根 K 线的 n 期最低值。
//
// 对应 cinar 的 trend.MovingMin。典型用法 ta.MovingMin(20) 或
// ta.MovingMin(20, SrcLow)。
//
// 默认使用 SrcClose；要指定其他源传第二个参数。
// 窗口内不足 n 根时返回 0，不报错。
func (t *Ta) MovingMin(n int, src ...string) (float64, error) {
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

	p := t.movingMinParam(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) movingMinParam(n int, src string) *movingMinParam {
	for _, p := range t.movingMinParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := newMovingMinParam(n, src)
	t.movingMinParams = append(t.movingMinParams, p)
	return p
}
