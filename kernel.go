package main

import (
	"errors"
	"math"
)

// 滤波器名称，取值与原脚本的 _filter 参数一致（区分大小写）。
const (
	FilterNone    = "No Filter" // 直接输出第一遍的结果
	FilterSmooth  = "Smooth"    // 再平滑一次：输出第二遍的结果
	FilterZeroLag = "Zero Lag"  // 2*第一遍 - 第二遍：把滞后反向推回去
)

// ErrBadFilter 表示 _filter 传了原脚本没有的滤波器名称。
//
// 原脚本对未知滤波器返回 na；这里改成显式报错 —— 名字打错是最常见的失败方式，
// 静默返回 NaN 会让人查很久。NaN 只留给"窗口里还不够 n 根 K 线"这一种情况。
var ErrBadFilter = errors.New("ta: unknown kernel filter")

// kernelKind 是核函数种类。
type kernelKind uint8

const (
	kernelRationalQuadratic kernelKind = iota
	kernelGaussian
	kernelPeriodic
	kernelLocallyPeriodic
)

// kernelParam 是一个具体 (核函数, 参数, 价格源) 组合的运行状态。
//
// 四个核指标共用同一套骨架，差别只在权重 w(i) 怎么算（i 是"往回数第几根"，从 0 开始）：
//
//	RationalQuadratic  w = (1 + i² / (2*rw*lookback²)) ^ (-rw)
//	Gaussian           w = exp(-i² / (2*lookback²))
//	Periodic           w = exp(-2*sin²(π*i/period) / lookback²)
//	LocallyPeriodic    w = 周期核 × 高斯核
//
// 每根 K 线做两次同样的核加权平均，再做一次线性的滤波器组合：
//
//	delt1 = Σ w(i)*src[g-i] / Σ w(i)     ← 第一遍，作用在源数据上
//	delt2 = Σ w(i)*delt1[g-i] / Σ w(i)   ← 第二遍，作用在第一遍的结果上
//	No Filter → delt1
//	Smooth    → delt1 - (delt1 - delt2)  ← 原脚本的写法，展开就是 delt2
//	Zero Lag  → delt1 + delt1 - delt2    ← 2*delt1 - delt2，把第二遍的滞后反向推回去
//
// Smooth 按原样写成一减一加而不是直接返回 delt2，是为了与 Pine 的浮点运算序列逐位一致
// （同 KDJSMA 里把 2/3、1/3 写成 0.666/0.334 的理由）；两者只差最后一位的舍入。
//
// 权重表是常数：w(i) 只跟"往回数第 i 根"有关，与当前是第几根 K 线无关，所以整张表
// （含归一化用的分母 wSum）在参数组合创建时算一次就够，之后每根只做乘加，内层没有
// exp / pow / sin。第二遍的核与权重和第一遍完全相同，连 wSum 都共用同一个。
//
// 三种滤波器只是 delt1 / delt2 的线性组合，所以它们共用一份状态：滤波器不进参数组合的键
// （见 kernelCalc），同一个 (核, 参数, 源) 下换个滤波器调用不会重算任何东西。
//
// 窗口长度 n = lookback + startAtBar + 1 根，上下两遍都用这个 n，第一遍的结果按根存进一个
// n 槽的环形缓冲（槽位按全局序号取模定位，同 SMA / KDJ 的做法）。
//
// 为什么是 lookback + startAtBar + 1：原脚本写的是 for i = 0 to _size + startAtBar，
// 而 _size = array.size(array.from(_src)) 在 Pine 里恒为 1（array.from 不会收集历史，
// 它只是把这一个当前值装进数组），照字面翻译就变成"只看最后 startAtBar+2 根"，lookback
// 退化成纯粹的带宽、不再决定用多少根 K 线，与它自己的注释（"用于估算的K线数量"）矛盾。
// 这里按注释和原始库（KernelFunctions）的循环上界取 n = lookback + startAtBar + 1：
// startAtBar 的作用是把求和窗口往更早的根上延长。
//
// 状态大小 O(n)：权重表 n×8 B + 第一遍结果的环形缓冲 n×8 B，默认调用（8~16 + 25）时
// 约 550~680 B，与 K 线根数无关。每根的成本是 2n 次乘加 + 2 次取模，零分配。
//
// 暖机期：窗口里不足 n 根时第一遍取不到值，第二遍还要求连续 n 个有效的 delt1，于是最
// 后一根要等到第 2n-1 根才有效 —— 与原脚本里 _src[i] 越界得 na、na 顺着两次求和往外
// 传染完全一致。暖机期返回 NaN（原脚本的 na），用 math.IsNaN 判断。
//
// 滑窗透明：全局序号只增不减，已经算过的根不需要重算；窗口左移既不改已经返回过的数值，
// 也不需要搬运历史。指标被冷落超过一整个窗口后重新调用时，环里的 delt1 属于已经滑出
// 窗口的根，与新算出来的根不再连续，所以从窗口里重新暖机（见 advance）。
type kernelParam struct {
	kind           kernelKind
	lookback       int     // 核的带宽（不是窗口长度）
	startAtBar     int     // 求和窗口往更早的根上延长多少根
	period         int     // 仅 Periodic / LocallyPeriodic：函数重复之间的距离
	relativeWeight float64 // 仅 RationalQuadratic：时间框架的相对权重
	src            string

	// 以下是常数部分：参数组合创建时算好，reset 不动。
	n    int       // 窗口长度 = lookback + startAtBar + 1（以窗口容量为上限）
	w    []float64 // 核权重表，w[i] 对应"往回数第 i 根"；w[0] 恒为 1，所以 wSum >= 1
	wSum float64   // Σ w(i)，两遍归一化共用

	// 以下是随 K 线推进的部分。
	delt       []float64 // 第一遍结果的环形缓冲，槽位按全局序号取模定位
	deltFilled int       // 已经连续写入多少个有效的 delt1（上限 n）
	delt1      float64   // 最新一根的第一遍结果
	delt2      float64   // 最新一根的第二遍结果
	ck         int64     // 已计算到的全局序号；-1 表示还没算过
}

// newKernelParam 创建并算好权重表。
//
// n 以窗口容量 t.max 为上限：lookback+startAtBar+1 比窗口还长时，更早的 K 线早被窗口
// 丢掉了、本来就取不到，只能按容量截断（核权重在带宽之外衰减很快，截断的影响有限）。
func newKernelParam(t *Ta, kind kernelKind, lookback, period, startAtBar int, relativeWeight float64, src string) *kernelParam {
	n := lookback + startAtBar + 1
	if n > t.max {
		n = t.max
	}
	p := &kernelParam{
		kind:           kind,
		lookback:       lookback,
		startAtBar:     startAtBar,
		period:         period,
		relativeWeight: relativeWeight,
		src:            src,
		n:              n,
		delt:           make([]float64, n),
		delt1:          math.NaN(),
		delt2:          math.NaN(),
		ck:             -1,
	}
	p.initWeights()
	return p
}

// initWeights 预计算核权重表与它的和。
//
// 表达式照抄原脚本，包括乘法的结合顺序（math.pow(_lookback, 2) * 2 * _relativeWeight
// 是 ((l²)*2)*rw，不是 (2*rw)*l²），只把 math.pow(x, 2) 写成 x*x —— 对整数来说是精确
// 相等的，少一次通用幂运算。整型乘法在 float64 下不会溢出（带宽远小于 2^26）。
//
// 这张表是唯一需要 exp / pow / sin 的地方，之后每根 K 线只做乘加。
func (p *kernelParam) initWeights() {
	l := float64(p.lookback)
	l2 := l * l
	sigma2 := 2 * l * l // 高斯核的分母：2 * lookback²
	rw := p.relativeWeight
	period := float64(p.period)

	p.w = make([]float64, p.n)
	p.wSum = 0
	for i := range p.w {
		x := float64(i)
		var w float64
		switch p.kind {
		case kernelRationalQuadratic:
			w = math.Pow(1+x*x/(l2*2*rw), -rw)
		case kernelGaussian:
			w = math.Exp(-x * x / sigma2)
		case kernelPeriodic:
			s := math.Sin(math.Pi * x / period)
			w = math.Exp(-2 * s * s / l2)
		case kernelLocallyPeriodic:
			// 周期核 × 高斯核：原脚本就是两个 exp 相乘，不合并成一个指数。
			s := math.Sin(math.Pi * x / period)
			w = math.Exp(-2*s*s/l2) * math.Exp(-x*x/sigma2)
		}
		p.w[i] = w
		p.wSum += w
	}
}

// reset 把随 K 线推进的部分清回冷启动，保留已算好的权重表。
func (p *kernelParam) reset() {
	clear(p.delt)
	p.deltFilled = 0
	p.delt1 = math.NaN()
	p.delt2 = math.NaN()
	p.ck = -1
}

// deltSlot 返回全局序号 g 在 delt 环形缓冲里的下标。
//
// 比 t.slot 多一步负数修正：g-i 在暖机期的头几根可能算出负数（虽然真正读到那里时
// deltFilled 一定够，不会读到），修正后无论如何都落在 [0, n) 里。
func (p *kernelParam) deltSlot(g int64) int {
	s := g % int64(p.n)
	if s < 0 {
		s += int64(p.n)
	}
	return int(s)
}

// bar 把状态推进到全局序号 g 这一根（含）。
//
// 前提：p.ck <= g。窗口里不足 n 根时第一遍直接给 NaN，不做"有多少根算多少根"的近似 ——
// 原脚本的 _src[i] 越界取到 na，na 会把整个加权和污染成 na，这里保持同样的语义。
//
// 第二遍要求环里连续 n 个 delt1 都有效：delt1 是 na 的那些根会把计数清零，于是从
// 第一个有效 delt1 起再数 n 根，第二遍才出值。这与原脚本里 na 顺着求和往外传播一致。
func (p *kernelParam) bar(t *Ta, g int64) {
	n64 := int64(p.n)

	// 第一遍：核加权平均源数据。
	var d1 float64
	if g-t.base+1 >= n64 {
		var sum float64
		for i, w := range p.w {
			sum += w * t.bars[t.slot(g-int64(i))].price(p.src)
		}
		d1 = sum / p.wSum
	} else {
		d1 = math.NaN()
	}

	p.delt[p.deltSlot(g)] = d1
	if math.IsNaN(d1) {
		p.deltFilled = 0
	} else if p.deltFilled < p.n {
		p.deltFilled++
	}

	// 第二遍：同样的核、同样的权重、同样的分母，作用在第一遍的结果上。
	if p.deltFilled >= p.n {
		var sum float64
		for i, w := range p.w {
			sum += w * p.delt[p.deltSlot(g-int64(i))]
		}
		p.delt2 = sum / p.wSum
	} else {
		p.delt2 = math.NaN()
	}
	p.delt1 = d1
	p.ck = g
}

// output 按滤波器把两根内部输出组合成对外的取值。
//
// 滤波器不进参数组合的键，所以这个组合发生在每次调用时，而不是每次推进时。
func (p *kernelParam) output(filter string) float64 {
	switch filter {
	case FilterNone:
		return p.delt1
	case FilterSmooth:
		return p.delt1 - (p.delt1 - p.delt2)
	case FilterZeroLag:
		return p.delt1 + p.delt1 - p.delt2
	}
	return math.NaN() // 不会走到：滤波器在入口就校验过了
}

// advance 把状态推进到全局序号 upto（含）。
//
// 两种情况下要重新暖机，而不是接着上次的位置往下算：
//
//   - ck < 0：这个组合刚创建（或刚 reset），delt 环里根本没有可用的第一遍结果；
//   - ck 已经滑出窗口（ck < base-1）：指标被冷落了超过一整个窗口，环里存的是若干根
//     之前的值，与新算出来的根不再连续，继续当窗口读就会读到别的根的 delt。
//
// 重新暖机只需把计数清零，不需要清空 delt 环：计数没写满 n 之前，第二遍一次都不会
// 去读环。这与 SMA 断档后必须清空窗口不同 —— SMA 的滚动和是"进出相抵"出来的，环里
// 留错值会直接算错；这里第二遍只按计数判断窗口是否完整。
//
// 重新暖机时还会再砍掉一批没人读的根：输出只用到最近 n 个 delt1，而第 upto-n+1 根的
// delt1 最多只需读 upto-2n+2 起的源数据，更早的根算出来也不会被第二遍读到。窗口攒满时
// 这一步把冷启动的量从 max 根降到 2n-1 根（500 根窗口、n=42 时约 6 倍）；窗口本身
// 不够长时 s 会被夹回窗口起点，退化成"从窗口最早一根慢慢暖"。
func (p *kernelParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if p.ck < 0 || start < t.base {
		if start < t.base {
			start = t.base
		}
		p.deltFilled = 0
		if s := upto - 2*int64(p.n) + 2; s > start {
			start = s
		}
	}
	for g := start; g <= upto; g++ {
		p.bar(t, g)
	}
	p.ck = upto
}

// kernelCalc 取出（或惰性创建）某个 (核, 参数, 价格源) 组合的状态。
//
// 滤波器不是键的一部分：No Filter / Smooth / Zero Lag 都只是 delt1、delt2 的线性组合，
// 三层需要的中间结果完全一样，共用一个状态既省内存也省掉重复的暖机。
//
// 与其他指标一样用线性扫描而不是 map：组合数通常只有个位数，几个 int / float / 字符串
// 比较比哈希一段字符串快得多，也省掉一处分配。
func (t *Ta) kernelCalc(kind kernelKind, lookback, period, startAtBar int, relativeWeight float64, src string) *kernelParam {
	for _, p := range t.kernelParams {
		if p.kind == kind && p.lookback == lookback && p.period == period &&
			p.startAtBar == startAtBar && p.relativeWeight == relativeWeight && p.src == src {
			return p
		}
	}
	p := newKernelParam(t, kind, lookback, period, startAtBar, relativeWeight, src)
	t.kernelParams = append(t.kernelParams, p)
	return p
}

// kernelSource 处理可选的 src 参数：不传（或传空串）就是收盘价，与其他指标一致。
func kernelSource(src []string) string {
	if len(src) > 0 && src[0] != "" {
		return src[0]
	}
	return SrcClose
}

// kernelFilterOK 报告滤波器名称是否是原脚本支持的那三个。
func kernelFilterOK(filter string) bool {
	return filter == FilterNone || filter == FilterSmooth || filter == FilterZeroLag
}

// RationalQuadratic 返回最新一根 K 线的有理二次核回归值。
//
// 有理二次核是"不同长度尺度的高斯核的无限求和"（David Mackay），相当于把多个带宽的高斯
// 核叠在一起，比单一高斯核更不容易被某个固定带宽绑住：
//
//	relativeWeight 越小 → 权重曲线越平滑拉伸，长时间框架对估算的影响越大（核的尾巴越重）
//	relativeWeight 越大 → 曲线越波动曲折；趋于无穷时退化成高斯核
//
// 参数沿用原脚本的顺序（源序列除外，它被挪到最后）：
//
//	rk, _ := ta.RationalQuadratic(8, 1, 25, FilterNone)          // 收盘价
//	rk, _ := ta.RationalQuadratic(8, 1, 25, FilterNone, SrcHigh) // 最高价
//
// 窗口长度与暖机期见 kernelParam 的说明；暖机期返回 NaN（原脚本的 na）。
// 首次调用会把窗口内能算的历史一次补齐，之后重复调用从上次算到的全局序号继续，
// 全程零分配。
func (t *Ta) RationalQuadratic(lookback int, relativeWeight float64, startAtBar int, filter string, src ...string) (float64, error) {
	if lookback < 1 || startAtBar < 0 || relativeWeight <= 0 {
		return 0, errBadParams
	}
	if !kernelFilterOK(filter) {
		return 0, ErrBadFilter
	}
	if t.count == 0 {
		return 0, errNoData
	}
	p := t.kernelCalc(kernelRationalQuadratic, lookback, 0, startAtBar, relativeWeight, kernelSource(src))
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.output(filter), nil
}

// Gaussian 返回最新一根 K 线的高斯核回归值。
//
// 高斯核（径向基函数 RBF）是这里最"标准"的核：权重按带宽 lookback 做正态衰减，
// 离当前越远的根影响越小。它是 rationalQuadratic 在相对权重趋于无穷时的极限，也是
// locallyPeriodic 的一半。
//
// 参数顺序与原脚本一致（源序列挪到最后）：
//
//	g, _ := ta.Gaussian(16, 25, FilterSmooth)          // 收盘价
//	g, _ := ta.Gaussian(16, 25, FilterSmooth, SrcHigh) // 最高价
//
// 窗口长度与暖机期见 kernelParam 的说明；暖机期返回 NaN（原脚本的 na）。
// 首次调用会把窗口内能算的历史一次补齐，之后重复调用从上次算到的全局序号继续，
// 全程零分配。
func (t *Ta) Gaussian(lookback, startAtBar int, filter string, src ...string) (float64, error) {
	if lookback < 1 || startAtBar < 0 {
		return 0, errBadParams
	}
	if !kernelFilterOK(filter) {
		return 0, ErrBadFilter
	}
	if t.count == 0 {
		return 0, errNoData
	}
	p := t.kernelCalc(kernelGaussian, lookback, 0, startAtBar, 0, kernelSource(src))
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.output(filter), nil
}

// Periodic 返回最新一根 K 线的周期核回归值。
//
// 周期核（David Mackay）适合建模"精确重复"的函数：权重按 sin 做周期性起伏，period 就是
// 函数重复之间的距离。注意它与高斯核在归一化上的差别 —— 它没有衰减到 0 的尾巴，
// 窗口里所有根都参与，所以 period 和窗口长度的关系直接决定结果。
//
// 参数顺序与原脚本一致（源序列挪到最后）：
//
//	pk, _ := ta.Periodic(8, 100, 25, FilterZeroLag)          // 收盘价
//	pk, _ := ta.Periodic(8, 100, 25, FilterZeroLag, SrcLow)  // 最低价
//
// 窗口长度与暖机期见 kernelParam 的说明；暖机期返回 NaN（原脚本的 na）。
// 首次调用会把窗口内能算的历史一次补齐，之后重复调用从上次算到的全局序号继续，
// 全程零分配。
func (t *Ta) Periodic(lookback, period, startAtBar int, filter string, src ...string) (float64, error) {
	if lookback < 1 || period < 1 || startAtBar < 0 {
		return 0, errBadParams
	}
	if !kernelFilterOK(filter) {
		return 0, ErrBadFilter
	}
	if t.count == 0 {
		return 0, errNoData
	}
	p := t.kernelCalc(kernelPeriodic, lookback, period, startAtBar, 0, kernelSource(src))
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.output(filter), nil
}

// LocallyPeriodic 返回最新一根 K 线的局部周期核回归值。
//
// 局部周期核是"随时间缓慢变化的周期函数"：周期核 × 高斯核，前者负责周期性、后者负责
// 把影响限制在当前附近。两个因子共用同一个 lookback（就是原脚本的写法），所以带宽同时
// 决定周期项的松紧和高斯项的衰减速度。
//
// 参数顺序与原脚本一致（源序列挪到最后）：
//
//	lp, _ := ta.LocallyPeriodic(8, 50, 25, FilterSmooth)          // 收盘价
//	lp, _ := ta.LocallyPeriodic(8, 50, 25, FilterSmooth, SrcOpen) // 开盘价
//
// 窗口长度与暖机期见 kernelParam 的说明；暖机期返回 NaN（原脚本的 na）。
// 首次调用会把窗口内能算的历史一次补齐，之后重复调用从上次算到的全局序号继续，
// 全程零分配。
func (t *Ta) LocallyPeriodic(lookback, period, startAtBar int, filter string, src ...string) (float64, error) {
	if lookback < 1 || period < 1 || startAtBar < 0 {
		return 0, errBadParams
	}
	if !kernelFilterOK(filter) {
		return 0, ErrBadFilter
	}
	if t.count == 0 {
		return 0, errNoData
	}
	p := t.kernelCalc(kernelLocallyPeriodic, lookback, period, startAtBar, 0, kernelSource(src))
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.output(filter), nil
}
