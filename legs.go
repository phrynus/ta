package main

// 共享状态腿（leg）。
//
// 本包的几个共享状态（emaParam / atrParam）都遵循同一套复用约定：指标优先
// 指向 t.emaParams / t.atrParams 里那个**共享实例**，于是同一段平滑/TR 递推
// 只跑一遍、内存只占一份；但共享状态只能往前推、不能回退，一旦它已经跑到我们
// 需要重放的位置之后，就必须改用一份**私有副本**，让共享状态原地不动、继续由
// Ta.EMA / Ta.ATR 驱动。
//
// 这套逻辑在 macdParam、demaLeg、supertrendParam 里各写过一遍。SuperTrend 之后
// 又有 ChandelierExit、KeltnerChannel 需要复用 ATR，KeltnerChannel 还要复用
// EMA —— 再复制粘贴几遍就会成为"每加一个共用者就多一处容易写错的分支"，
// 所以把它抽成两条腿，把判定条件收在一处。
//
// 与 supertrend.go 的判据保持一致：
//
//	ref.ck > start → 回退（真缺了不止一根）
//	ref.ck == start → 仍可用（那一根的值已经在 ref.val 里）
type atrLeg struct {
	n      int
	shared *atrParam // t.atrParams 里那个共享实例
	ref    *atrParam // 当前实际在用的：shared 或 &local
	local  atrParam  // 共享状态跑过头之后的私有副本
}

// newATRLeg 创建一条复用周期 n 的 ATR 的腿。
//
// 构造时就通过 t.atrParam(n) 拿到共享实例 —— 副作用是"只要有人用了 SuperTrend
// 或 ChandelierExit，ATR(n) 的状态就已经存在"，Ta.ATR(n) 直接读到同一份结果。
func newATRLeg(t *Ta, n int) atrLeg {
	return atrLeg{n: n, shared: t.atrParam(n)}
}

func (l *atrLeg) reset() {
	l.local = atrParam{n: l.n, ck: -1}
	l.ref = l.shared
}

// prepare 在开始逐根推进之前做一次回退判定，start 是本轮要重放的第一根。
func (l *atrLeg) prepare(start int64) {
	if l.ref.ck > start {
		l.local = atrParam{n: l.n, ck: -1}
		l.ref = &l.local
	}
}

// drive 把腿推进到全局序号 g（含）。已推到 g 时是空操作。
func (l *atrLeg) drive(t *Ta, g int64) {
	if l.ref.ck < g {
		l.ref.advance(t, g)
	}
}

// ready 报告 ATR 是否已经攒够初值。
func (l *atrLeg) ready() bool { return l.ref.init }

// val 返回当前的 ATR 值。
func (l *atrLeg) val() float64 { return l.ref.val }

// emaLeg 是一条"优先复用共享 EMA 状态、必要时回退到私有副本"的腿。
//
// 与 macdParam 里 fastRef/slowRef + localFast/localSlow 的用途完全一致，
// 判据与 demaLeg.align 一致（ref.ck == start 仍可用）。
type emaLeg struct {
	n      int
	shared *emaParam
	ref    *emaParam
	local  emaParam
}

// newEMALeg 创建一条复用 (周期, 价格源) 的 EMA 的腿。
func newEMALeg(t *Ta, n int, src string) emaLeg {
	return emaLeg{n: n, shared: t.emaCalc(n, src)}
}

// reset 让腿重新指向共享实例。
//
// local 用赋值从共享实例拷贝，是为了连 n / alpha / src 这些配置一起带过来
// （reset 只清数值，不动配置）。共享的 EMA 由 Ta.ResetIndicators 里
// emaParams 那一轮统一清零，这里不去动它。
func (l *emaLeg) reset() {
	l.local = *l.shared
	l.local.reset()
	l.ref = l.shared
}

// prepare 在开始逐根推进之前做一次回退判定。
func (l *emaLeg) prepare(start int64) {
	if l.ref.ck > start {
		l.local = *l.shared
		l.local.reset()
		l.ref = &l.local
	}
}

// drive 用源值 x 把腿推进到全局序号 g。已推到 g 时是空操作。
func (l *emaLeg) drive(x float64, g int64) {
	if l.ref.ck < g {
		l.ref.next(x, g)
	}
}

// val 返回当前的 EMA 值。
func (l *emaLeg) val() float64 { return l.ref.val }
