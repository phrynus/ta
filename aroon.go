package main

import (
	"fmt"
	"math"
)

// AroonValue 是一根 K 线的 Aroon 取值。
type AroonValue struct {
	Up   float64 // 100 · (n - 距窗口最高价多少根) / n
	Down float64 // 100 · (n - 距窗口最低价多少根) / n
}

func (v AroonValue) String() string {
	return fmt.Sprintf("up: %.0f, down: %.0f", v.Up, v.Down)
}

// aroonParam 是一个具体周期 n 的 Aroon 运行状态。
//
//	Up   = 100 · (n - sinceHigh) / n
//	Down = 100 · (n - sinceLow)  / n
//
// 其中 sinceHigh / sinceLow 是"距窗口内最近一次出现最高价 / 最低价有多少根"
// （0 表示就是最新一根，并列时取最近的一根）。
//
// 对应 cinar 的 trend.Aroon（默认 25）。
//
// 两处照抄 cinar 的细节：价格源是 **high / low**（不是收盘价），输出会被
// **取整**（cinar 对它调了 RoundDigits(...,0)）—— 这是全包唯一取整的指标。
//
// 状态是 O(n)：两个 winExt，与 K 线根数无关。
type aroonParam struct {
	n int

	hi winExt
	lo winExt

	val AroonValue
	ck  int64
}

func newAroonParam(n int) *aroonParam {
	return &aroonParam{n: n, hi: newWinExt(n), lo: newWinExt(n), ck: -1}
}

func (p *aroonParam) reset() {
	p.hi.reset()
	p.lo.reset()
	p.val = AroonValue{}
	p.ck = -1
}

func (p *aroonParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	p.hi.push(k.High, g)
	p.lo.push(k.Low, g)

	sinceHigh := p.hi.argMax(g)
	sinceLow := p.lo.argMin(g)
	if sinceHigh < 0 || sinceLow < 0 {
		p.val = AroonValue{}
		p.ck = g
		return
	}
	nf := float64(p.n)
	p.val = AroonValue{
		Up:   math.Round((nf - float64(sinceHigh)) / nf * 100),
		Down: math.Round((nf - float64(sinceLow)) / nf * 100),
	}
	p.ck = g
}

func (p *aroonParam) advance(t *Ta, upto int64) {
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

// Aroon 返回最新一根 K 线的 Aroon 上下两条线，取值 0–100（已取整）。
//
// 对应 cinar 的 trend.Aroon（默认 25）。典型用法 ta.Aroon(25)。
//
// 读法：Up 高说明"最近创过新高"，Down 高说明"最近创过新低"。两者之差
// （Aroon 摆动）比单看一条更常用；Up 从 100 掉下来是趋势转弱的最早提示之一。
// 注意最小值不是 0 而是 100/n。
//
// 窗口内不足 n 根时两条线都是 0，不报错。
func (t *Ta) Aroon(n int) (AroonValue, error) {
	if n < 1 {
		return AroonValue{}, errBadParams
	}
	if t.count == 0 {
		return AroonValue{}, errNoData
	}

	p := t.aroonParam(n)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) aroonParam(n int) *aroonParam {
	for _, p := range t.aroonParams {
		if p.n == n {
			return p
		}
	}
	p := newAroonParam(n)
	t.aroonParams = append(t.aroonParams, p)
	return p
}
