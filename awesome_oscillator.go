package main

// aoParam 是一个具体 (短, 长) 组合的动量震荡运行状态。
//
// AO（Awesome Oscillator，动量震荡）比较中价的两条算术均线：
//
//	median = (High + Low) / 2
//	AO     = SMA_short(median) - SMA_long(median)
//
// 对应 cinar 的 momentum.AwesomeOscillator（默认 5 / 34）。
//
// 两个窗口和都作用在派生序列（中价）上，所以用 winSum 而不是 smaParam；
// 两条均线是同一序列、不同周期，天然按根对齐，不需要 cinar 那个短边 Skip 28 的位移。
//
// 状态是 O(short + long)，与 K 线根数无关。
type aoParam struct {
	short, long int

	shortSum winSum
	longSum  winSum

	val float64
	ck  int64
}

func newAOParam(short, long int) *aoParam {
	return &aoParam{
		short:    short,
		long:     long,
		shortSum: newWinSum(short),
		longSum:  newWinSum(long),
		ck:       -1,
	}
}

func (p *aoParam) reset() {
	p.shortSum.reset()
	p.longSum.reset()
	p.val = 0
	p.ck = -1
}

func (p *aoParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	median := (k.High + k.Low) * 0.5

	s := p.shortSum.push(median, g)
	l := p.longSum.push(median, g)

	if !p.longSum.ready() {
		p.val = 0
		p.ck = g
		return
	}
	p.val = s/float64(p.short) - l/float64(p.long)
	p.ck = g
}

func (p *aoParam) advance(t *Ta, upto int64) {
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

// AwesomeOscillator 返回最新一根 K 线的动量震荡值。
//
// 对应 cinar 的 momentum.AwesomeOscillator（默认 5 / 34）。
// 典型用法 ta.AwesomeOscillator(5, 34)。
//
// 它是 MACD 的"简化版"：用中价代替收盘价、用算术均线代替 EMA，少了 signal 线，
// 所以更灵敏也更毛糙。常见用法是零轴穿越（趋势转向）和双峰背离（动能衰竭）。
//
// 窗口内不足 long 根时返回 0，不报错。
func (t *Ta) AwesomeOscillator(short, long int) (float64, error) {
	if short < 1 || long < 1 {
		return 0, errBadParams
	}
	if t.count == 0 {
		return 0, errNoData
	}

	p := t.aoParam(short, long)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) aoParam(short, long int) *aoParam {
	for _, p := range t.aoParams {
		if p.short == short && p.long == long {
			return p
		}
	}
	p := newAOParam(short, long)
	t.aoParams = append(t.aoParams, p)
	return p
}
