package main

import (
	"fmt"
	"math"
)

// 趋势方向，取值与 Pine 的 ta.supertrend 一致。
const (
	DirUp   = -1 // 向上：超级趋势线是下轨
	DirDown = 1  // 向下：超级趋势线是上轨
)

// SuperTrendValue 是一根 K 线的超级趋势取值。
//
// 按值返回，理由同 KDJValue：指针版本每次调用都要堆分配一个对象并装箱。
type SuperTrendValue struct {
	// Line 是超级趋势线：方向为 DirDown 时取最终上轨，为 DirUp 时取最终下轨。
	Line float64
	// Dir 是趋势方向：DirUp(-1) 或 DirDown(1)；暖机未完成（ATR 还没就绪）时为 0。
	//
	// 注：Pine 在暖机期 direction 是 1、supertrend 是 na，两条 plot 都不落点；
	// 这里统一用 Dir == 0 + Line == NaN 表示"无值"，画出来与 Pine 一致。
	Dir int
}

// Valid 报告这根 K 线的超级趋势是否已经算出来了（ATR 已就绪）。
func (v SuperTrendValue) Valid() bool { return v.Dir != 0 }

func (v SuperTrendValue) String() string {
	return fmt.Sprintf("line: %.4f, dir: %d", v.Line, v.Dir)
}

// supertrendParam 是一个具体 (factor, atrPeriod) 组合的 Supertrend 运行状态。
//
// 状态是常数大小（144 B，含回退用的私有 ATR），与 K 线根数无关。ATR 不另算
// 一份：atr 平时指向 t.atrParams 里那个共享实例，ATR(n) 与 SuperTrend(f, n)
// 用同一个状态，TR 递推只跑一遍、内存只占一份。
//
// 递推式与 Pine 的 ta.supertrend 一致（src = hl2）：
//
//	src      = (high + low) / 2
//	rawUpper = src + factor * atr
//	rawLower = src - factor * atr
//	lower    = rawLower > 上根 lower 或 上根 close < 上根 lower ? rawLower : 上根 lower
//	upper    = rawUpper < 上根 upper 或 上根 close > 上根 upper ? rawUpper : 上根 upper
//
//	ATR 未就绪              → dir = DirDown
//	上根 line == 上根 upper → dir = close > upper ? DirUp : DirDown
//	否则                    → dir = close < lower ? DirDown : DirUp
//
//	line = dir == DirUp ? lower : upper
//
// 和 EMA/ATR 一样，滑窗对它透明：全局序号只增不减，已经算过的根不重算。
type supertrendParam struct {
	factor float64
	n      int

	// ATR 复用：shared 是 t.atrParams 里那个共享实例，正常情况下 atr 就指向它，
	// ATR(n) 与 SuperTrend(f, n) 共用一个状态，TR 递推只跑一遍、内存只占一份。
	// 只有共享状态已经跑到我们要重放的位置之前时才改用 local（见 advance）。
	shared *atrParam
	atr    *atrParam
	local  atrParam

	// 上一根最终确定的上下轨，以及上一根的收盘与超级趋势线。
	// ready 为 false 表示上一根的 ATR 还是 na（Pine 里 nz(...) 会把上根轨道
	// 退化成 0，等价于"首根有效轨道直接取原始值"，这里用 ready 表达更直白）。
	ready                bool
	prevUpper, prevLower float64
	prevClose            float64
	prevLine             float64

	ck   int64 // 已计算到的全局序号；-1 表示未计算
	last SuperTrendValue
}

// reset 只清本指标自己的状态；共享的 ATR 由 Ta.Reset 里 atrParams 那一轮统一清零。
func (p *supertrendParam) reset() {
	p.ready = false
	p.prevUpper, p.prevLower = 0, 0
	p.prevClose, p.prevLine = 0, 0
	p.ck = -1
	p.last = SuperTrendValue{}
	p.local = atrParam{n: p.n, ck: -1}
	p.atr = p.shared
}

// bar 处理全局序号 g 这一根。
//
// 前提：调用前 ATR 状态已经算到 g（p.atr.ck == g）。
func (p *supertrendParam) bar(t *Ta, g int64) {
	k := &t.bars[t.slot(g)]
	ready := p.atr.init

	if !ready {
		// 暖机：ATR 还没攒够，不输出任何值。
		p.last = SuperTrendValue{Line: math.NaN()}
	} else {
		src := (k.High + k.Low) * 0.5
		rawUpper := src + p.factor*p.atr.val
		rawLower := src - p.factor*p.atr.val

		upper, lower := rawUpper, rawLower
		if p.ready {
			// 轨道只允许朝趋势方向收窄：价格没有反向突破就不放开。
			if !(rawLower > p.prevLower || p.prevClose < p.prevLower) {
				lower = p.prevLower
			}
			if !(rawUpper < p.prevUpper || p.prevClose > p.prevUpper) {
				upper = p.prevUpper
			}
		}

		dir := DirDown
		if p.ready {
			if p.prevLine == p.prevUpper {
				if k.Close > upper {
					dir = DirUp
				}
			} else if k.Close >= lower {
				dir = DirUp
			}
		}

		line := upper
		if dir == DirUp {
			line = lower
		}
		p.last = SuperTrendValue{Line: line, Dir: dir}
		p.prevUpper, p.prevLower = upper, lower
	}

	p.ready = ready
	p.prevClose = k.Close
	p.prevLine = p.last.Line
}

// advance 把状态推进到全局序号 upto（含）。
//
// ATR 是逐根驱动的：每根先让 ATR 状态走到这根，再走 supertrend 自己的常数次
// 运算，所以既不会重复算 ATR，也不会为 ATR 存历史。
func (p *supertrendParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}

	// 共享的 ATR 可能已经被独立的 ATR(n) 调用推到了 start 之前：那样它手里
	// 只剩最后一根的数值，取不回我们要重放的那几根。ATR 是确定性递推，从窗口
	// 最早一根重放就能得到同一序列，但重放会移动它自己的暖机锚点，从而改掉
	// ATR(n) 已经给出过的结果（窗口小时实测偏差可到 0.5%）。
	//
	// 所以这里改用一份私有状态来重放：共享状态原地不动，继续由 ATR(n) 驱动，
	// 两边各自得到自己该有的序列。私有状态从窗口最早一根起算，所以重放出的
	// ATR 正好等于"这个组合第一次被调用时"会得到的那一份。
	//
	// 触发条件不常见（同周期 + SuperTrend 比 ATR 落后两根以上），并且只发生
	// 一次：之后这个组合一直用私有状态，与共享状态再无交集。
	if p.atr.ck > start {
		p.local = atrParam{n: p.n, ck: -1}
		p.atr = &p.local
	}

	for g := start; g <= upto; g++ {
		if p.atr.ck < g {
			p.atr.advance(t, g)
		}
		p.bar(t, g)
	}
	p.ck = upto
}

// SuperTrend 返回最新一根 K 线的超级趋势线与趋势方向。
//
// 对应 Pine 的 ta.supertrend(factor, atrPeriod)：ta.SuperTrend(3, 10)。
// 典型的 factor 是 3，atrPeriod 是 10。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号
// 继续，全程零分配。窗口内不足 atrPeriod 根时返回 Dir == 0 + NaN，不报错
// （和 ATR 未满窗返回 0 一致）。
//
// ATR 复用：SuperTrend(3, 10) 与 ATR(10) 共用同一份 ATR 状态，TR 递推只跑
// 一遍、内存只占一份，两个 API 的调用顺序没有要求（见 advance 里私有状态
// 回退的说明）。
func (t *Ta) SuperTrend(factor float64, atrPeriod int) (SuperTrendValue, error) {
	if !(factor > 0) || atrPeriod < 1 { // !(factor > 0) 同时挡掉 0、负数和 NaN
		return SuperTrendValue{}, errBadParams
	}
	if t.count == 0 {
		return SuperTrendValue{}, errNoData
	}

	p := t.supertrendParam(factor, atrPeriod)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.last, nil
}

// supertrendParam 取出（或惰性创建）某个参数组合的状态。
func (t *Ta) supertrendParam(factor float64, atrPeriod int) *supertrendParam {
	for _, p := range t.stParams {
		if p.factor == factor && p.n == atrPeriod {
			return p
		}
	}
	p := &supertrendParam{
		factor: factor,
		n:      atrPeriod,
		shared: t.atrParam(atrPeriod), // 与 ATR(n) 共用同一份 ATR 状态
		ck:     -1,
	}
	p.atr = p.shared
	p.local = atrParam{n: atrPeriod, ck: -1}
	t.stParams = append(t.stParams, p)
	return p
}
