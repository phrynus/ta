package main

import "fmt"

// ChandelierValue 是一根 K 线的吊灯止损取值。
type ChandelierValue struct {
	Long  float64 // 多头止损：n 根最高价 - mult·ATR
	Short float64 // 空头止损：n 根最低价 + mult·ATR
}

func (v ChandelierValue) String() string {
	return fmt.Sprintf("long: %.4f, short: %.4f", v.Long, v.Short)
}

// chandelierParam 是一个具体 (周期, 倍数) 组合的吊灯止损运行状态。
//
//	Long  = max_n(High) - mult·ATR_n
//	Short = min_n(Low)  + mult·ATR_n
//
// 对应 cinar 的 volatility.ChandelierExit（默认 22 / 3）。
//
// ATR 复用：atr 腿平时指向 t.atrParams 里那个共享实例，ATR(n) 与
// ChandelierExit(n, m) 共用同一份 TR 递推；共享状态跑过头时才回退到私有副本
// （见 legs.go 的说明）。两个极值窗口各一份 winExt。
//
// 状态是 O(n)（两个极值窗口）+ 常数，与 K 线根数无关。
type chandelierParam struct {
	n    int
	mult float64

	hi  winExt
	lo  winExt
	atr atrLeg

	val ChandelierValue
	ck  int64
}

func newChandelierParam(t *Ta, n int, mult float64) *chandelierParam {
	p := &chandelierParam{
		n:    n,
		mult: mult,
		hi:   newWinExt(n),
		lo:   newWinExt(n),
		atr:  newATRLeg(t, n),
		ck:   -1,
	}
	p.reset()
	return p
}

func (p *chandelierParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.atr.reset()
	p.val = ChandelierValue{}
	p.ck = -1
}

func (p *chandelierParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.hi.push(k.High, g)
	p.lo.push(k.Low, g)

	if !p.atr.ready() {
		// ATR 还没攒够：不输出任何值（与 SuperTrend 暖机期一致）。
		p.val = ChandelierValue{}
		return
	}
	hi, okHi := p.hi.max()
	lo, okLo := p.lo.min()
	if !okHi || !okLo {
		p.val = ChandelierValue{}
		return
	}
	a := p.mult * p.atr.val()
	p.val = ChandelierValue{Long: hi - a, Short: lo + a}
}

func (p *chandelierParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	p.atr.prepare(start)

	for g := start; g <= upto; g++ {
		p.atr.drive(t, g)
		p.bar(t, g)
	}
	p.ck = upto
}

// ChandelierExit 返回最新一根 K 线的吊灯止损多空两条线。
//
// 对应 cinar 的 volatility.ChandelierExit（默认 22 / 3）。
// 典型用法 ta.ChandelierExit(22, 3)。
//
// 它是"跟踪止损"：多头持仓时把止损挂在 max_n(High) - mult·ATR 上，空头持仓时
// 挂在 min_n(Low) + mult·ATR 上。两条线只会朝有利方向移动（因为极值在走），
// 所以一旦挂上就不会反向放松。
//
// 与 SuperTrend 的分工：SuperTrend 会在同一根上二选一给出唯一的一条线并翻转方向，
// ChandelierExit 把多空两条都给出来，由调用方按自己的持仓方向选。
//
// ATR 复用：ChandelierExit(n, m) 与 ATR(n) 共用同一份 ATR 状态，TR 递推只跑
// 一遍、内存只占一份，两个 API 的调用顺序没有要求。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。ATR 未就绪（窗口内不足 n 根）时两条线都是 0，不报错。
func (t *Ta) ChandelierExit(n int, mult float64) (ChandelierValue, error) {
	if n < 1 || !(mult > 0) { // !(mult > 0) 同时挡掉 0、负数和 NaN
		return ChandelierValue{}, errBadParams
	}
	if t.count == 0 {
		return ChandelierValue{}, errNoData
	}

	p := t.chandelierParam(n, mult)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) chandelierParam(n int, mult float64) *chandelierParam {
	for _, p := range t.chandelierParams {
		if p.n == n && p.mult == mult {
			return p
		}
	}
	p := newChandelierParam(t, n, mult)
	t.chandelierParams = append(t.chandelierParams, p)
	return p
}
