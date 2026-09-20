package main

import (
	"errors"
	"strconv"

	"github.com/adshao/go-binance/v2/futures"
)

// 价格来源。
const (
	SrcOpen   = "open"
	SrcHigh   = "high"
	SrcLow    = "low"
	SrcClose  = "close"
	SrcVolume = "volume"
)

// errNoData 表示还没有任何 K 线数据。
var errNoData = errors.New("ta: no kline data")

// errBadParams 表示指标参数非法（必须 >= 1）。
var errBadParams = errors.New("ta: params must be >= 1")

// Ta 是一份定长的 K 线窗口，加上挂在它上面的指标运行状态。
//
// 内存模型（max = 1000 时）：
//
//	bars       1000 × 48 B = 48 KB   ← 唯一随窗口大小增长的部分
//	每个指标   每个 (指标, 参数) 组合约 200 B，与窗口大小无关
//
// 整个 Ta 里没有一个引用类型的字段（bars 是值切片，指标状态是定长结构），
// GC 的扫描清单长度与 K 线根数、指标数量都无关。对比旧实现：
//
//	per-bar map[string]interface{}  空 map 48 B + 首次写入 bucket 272 B
//	interface{} 装箱                每个 float64 一个 16 B 堆对象
//	[]*Kline                        每根 8 B 指针 + 独立 64 B size class 分配
//	reslice 式 trim                  被裁掉的历史仍被底层数组引用，永不回收
//
// 序号模型：每根 K 线有一个全局序号 g（从 0 递增，只增不减）。
// bars 是环形缓冲，全局序号 g 的物理位置是 g % max；因为窗口内任意
// 两根的序号差 < max，同一时刻不会互相覆盖。
//
// 指标只需要记住"上一步的数值"和"算到哪个序号"，滑动对它们完全透明。
type Ta struct {
	max   int
	count int
	// base 是窗口第 0 根的全局序号；g 是最新一根的全局序号。
	// 不变式：count == 0 时 g == -1，否则 count == g - base + 1。
	base int64
	g    int64
	bars []Kline

	// 指标状态按参数组合惰性追加到这里。每个组合的状态都是常数大小，
	// 与 K 线根数无关；通常只有 1–4 个组合，线性扫描比哈希查找更快，
	// 也省掉了一个 map 的分配和一处 GC 根。
	emaParams    []*emaParam
	kdjParams    []*kdjParam
	atrParams    []*atrParam
	stParams     []*supertrendParam
	macdParams   []*macdParam
	rsiParams    []*rsiParam
	smaParams    []*smaParam
	kdjsmaParams []*kdjsmaParam

	// MACDDEMA 是 MACD 的 DEMA 变种（见 macd_dema.go）：状态独立于 MACD，但两条腿的
	// 第一级 EMA 与 t.emaParams 共享。
	macddemaParams []*macddemaParam

	// 核回归一族（有理二次核 / 高斯核 / 周期核 / 局部周期核）共用一种状态，见 kernel.go。
	kernelParams []*kernelParam

	// 以下三个是"共享原语"：它们本身也是指标（RMA/SMMA、WMA、MovingStd），
	// 但更重要的身份是后面一大批指标的底层算子。放在这里集中声明，是因为
	// 它们的复用关系和 EMA/SMA/ATR 同级 —— 例如布林带族与 Z-Score 共用
	// stdevParams 里那一份方差，HMA 与 Coppock 共用 wmaParams 里那几条加权和。
	rmaParams   []*rmaParam
	wmaParams   []*wmaParam
	stdevParams []*stdevParam

	// 成交量家族（volume.go）。AD 与 VPT 没有参数组合，直接内嵌（同 obv）；
	// 其余按参数惰性追加。
	ad         adParam
	vpt        vptParam
	cmfParams  []*cmfParam
	emvParams  []*emvParam
	fiParams   []*fiParam
	kvoParams  []*kvoParam
	mfiParams  []*mfiParam
	nviParams  []*nviParam
	vwapParams []*vwapParam

	// 波动率家族（volatility.go）。其中 chandelier / keltner 各持有一条指向
	// 共享 atrParams / emaParams 的腿，所以它们的 reset 必须排在共享状态之后
	// （ResetIndicators 里确实是这个顺序）。
	accelParams      []*accelParam
	chandelierParams []*chandelierParam
	chopParams       []*chopParam
	donchianParams   []*donchianParam
	hvParams         []*hvParam
	keltnerParams    []*keltnerParam
	poParams         []*poParam
	ulcerParams      []*ulcerParam

	// 动量家族（momentum.go）。elder / ppo 各持有一条指向共享 emaParams 的腿，
	// 所以它们的 reset 同样要排在 emaParams 之后。chaikin 直接用 t.ad 那份累计状态。
	stochParams        []*stochParam
	slowStochParams    []*slowStochParam
	stochOscParams     []*stochOscParam
	williamsParams     []*williamsParam
	aoParams           []*aoParam
	chaikinParams      []*chaikinParam
	elderParams        []*elderParam
	qstickParams       []*qstickParam
	crsiParams         []*crsiParam
	ehlersFisherParams []*ehlersFisherParam
	fisherParams       []*fisherParam
	ppoParams          []*ppoParam
	rviParams          []*rviParam
	uoParams           []*uoParam
	tdParams           []*tdParam
	ichimokuParams     []*ichimokuParam
	coppockParams      []*coppockParam
	stochRsiParams     []*stochRsiParam

	// Streak 没有参数组合，整个 Ta 只有一份状态，直接内嵌（同 obv / ad / vpt）。
	streak streakParam

	// Pring 特殊 K 的参数（12 条支路的周期与权重）是指标定义的一部分、不可调，
	// 所以同样直接内嵌一份。它是本包状态最重的单个指标（约 21 KB），
	// 但这是指标定义决定的，与 K 线根数无关。
	prings pringsParam

	// 趋势家族（trend 包）。其中 apo / dema / tema / trix / stc 各持指向共享
	// emaParams 的腿，hma 持指向共享 wmaParams 的引用 —— 它们的 reset 都排在
	// 共享状态之后（ResetIndicators 里确实是这个顺序）。
	//
	// 无状态的几个不在这里：BOP、TypicalPrice、WeightedClose 只读最新一根，
	// 不需要任何缓存（同 MFM / MFV / IBS）。
	apoParams       []*apoParam
	aroonParams     []*aroonParam
	cciParams       []*cciParam
	cfoParams       []*cfoParam
	demaParams      []*demaParam
	dpoParams       []*dpoParam
	hmaParams       []*hmaParam
	kamaParams      []*kamaParam
	kstParams       []*kstParam
	massParams      []*massParam
	mcginleyParams  []*mcginleyParam
	mlsParams       []*mlsParam
	mlrParams       []*mlrParam
	movingMaxParams []*movingMaxParam
	movingMinParams []*movingMinParam
	movingSumParams []*movingSumParam
	pivotParams     []*pivotParam
	rocParams       []*rocParam
	slopeParams     []*slopeParam
	t3Params        []*t3Param
	temaParams      []*temaParam
	trimaParams     []*trimaParam
	trixParams      []*trixParam
	tsiParams       []*tsiParam
	vwmaParams      []*vwmaParam
	stcParams       []*stcParam

	// OBV 没有任何参数组合，整个 Ta 只有一份状态，所以不像其他指标那样挂在
	// "按参数惰性追加"的切片里，而是直接内嵌一个值字段：没有查找、没有指针、
	// 没有堆分配，未调用过 OBV 时只多占 24 B。
	obv obvParam
}

// slot 返回全局序号 g 在环形缓冲里的物理下标。
func (t *Ta) slot(g int64) int { return int(g % int64(t.max)) }

// Kline 是一根 K 线的行情数据（48 B：1 个 int64 + 5 个 float64，不含指针）。
//
// 指标值不放在这里：一根 K 线会被多少指标、多少种参数组合使用是未知的，
// 塞进结构体就必须为每种组合预留字段（按组合数放大每根 48 B 的开销），
// 而实际上任何时刻只需要读到最新一根的指标值。
type Kline struct {
	Ts     int64
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// price 返回指定价格源的取值。走常量比较，不拼字符串、不查 map、不分配。
func (k *Kline) price(src string) float64 {
	switch src {
	case SrcOpen:
		return k.Open
	case SrcHigh:
		return k.High
	case SrcLow:
		return k.Low
	case SrcVolume:
		return k.Volume
	}
	return k.Close
}

// New 创建一个最多保留 max 根 K 线的窗口。
//
// 内存一次分配完毕，写入过程中不再做任何堆分配。
func New(max int) *Ta {
	if max < 1 {
		max = 1
	}
	return &Ta{
		max:  max,
		bars: make([]Kline, max),
		g:    -1,
		// obv 的 ck 沿用其他指标的约定：-1 表示"还没算过"。这里必须显式写，
		// 否则零值 0 会被当成"第 0 根已经算过"，把窗口的第一根整个漏掉。
		obv: obvParam{ck: -1},
		// prings 带 24 个切片（12 条支路的 ring 与 sum），零值会让槽位取模除零，
		// 所以必须在构造时就把它们分配好。
		prings: *newPringsParam(),
	}
}

// Last 返回最新一根 K 线。
//
// 返回的指针指向窗口内部，下一次 Load 之后可能指向别的 K 线；
// 需要长期保存请拷贝值。
func (t *Ta) Last() *Kline { return &t.bars[t.slot(t.g)] }

// Load 用币安的返回初始化窗口。
//
// klines 按时间升序；last=true 时丢弃最后一根（通常是尚未收盘的那根）。
// 只保留末尾 max 根并直接拷进定长缓冲，被裁掉的历史不解析、不保留、不留引用，
// 因此不存在旧实现里 Load(5000, max=1000) 会常驻 3999 根废 K 线的问题。
//
// Load 之后所有指标状态归零，首次调用指标时会自动补齐。
func (t *Ta) Load(klines []*futures.Kline, last bool) error {
	n := len(klines)
	if last {
		n--
	}
	if n < 0 {
		n = 0
	}
	if n > t.max {
		klines = klines[n-t.max : n] // 只取最后 max 根
		n = t.max
	}

	t.Reset()

	for i := 0; i < n; i++ {
		k := klines[i]
		// 此时 g == i-1 且 i < max，物理下标正好是 i。
		dst := &t.bars[i]
		dst.Ts = k.OpenTime / 1000
		dst.Open = parseFloat(k.Open)
		dst.High = parseFloat(k.High)
		dst.Low = parseFloat(k.Low)
		dst.Close = parseFloat(k.Close)
		dst.Volume = parseFloat(k.Volume)
	}
	t.count = n
	t.g = int64(n) - 1
	return nil
}

// Add 追加一根 K 线；窗口已满时丢弃最旧的一根。
//
// 字符串形式保留是为了兼容"直接拿币安原始数据"的调用方式；
// 如果调用方已经解析过，用 AddKline 可以省掉一次解析。
func (t *Ta) Add(ts int64, open, high, low, close, volume string) {
	t.AddKline(ts,
		parseFloat(open), parseFloat(high), parseFloat(low),
		parseFloat(close), parseFloat(volume))
}

// AddKline 用已解析好的数值追加一根 K 线。
//
// 窗口满时只是把 base 往前挪一格，新数据写进 g%max 这个槽位，
// 覆盖掉那条被移出窗口的记录：没有搬移、没有分配、没有死引用。
func (t *Ta) AddKline(ts int64, open, high, low, close, volume float64) {
	if t.count >= t.max {
		t.base++
	} else {
		t.count++
	}
	t.g++

	dst := &t.bars[t.slot(t.g)]
	dst.Ts = ts
	dst.Open, dst.High, dst.Low, dst.Close, dst.Volume = open, high, low, close, volume
}

// Reset 清空窗口但保留已分配的内存，适合长时间运行里循环复用。
func (t *Ta) Reset() {
	t.count = 0
	t.base = 0
	t.g = -1
	t.ResetIndicators()
}

// ResetIndicators 把指标状态清回冷启动，但保留窗口里的 K 线。
//
// 指标下次被调用时会重新把窗口内能算的历史补齐，也就是回到"刚 Load 完"的状态。
// 用于在同一份行情上重新量一遍指标成本，或者只丢指标状态而保留数据。
//
// 顺序有讲究：Supertrend 和 MACD 各有一份指向共享状态的引用（atrParams /
// emaParams 里的实例），它们的 reset 会把引用重新指回共享实例，所以要放在对应
// 的共享状态之后。
func (t *Ta) ResetIndicators() {
	for _, p := range t.emaParams {
		p.reset()
	}
	for _, p := range t.kdjParams {
		p.reset()
	}
	for _, p := range t.atrParams {
		p.reset()
	}
	for _, p := range t.stParams {
		p.reset()
	}
	for _, p := range t.macdParams {
		p.reset()
	}
	for _, p := range t.macddemaParams {
		p.reset()
	}
	for _, p := range t.rsiParams {
		p.reset()
	}
	for _, p := range t.smaParams {
		p.reset()
	}
	for _, p := range t.kdjsmaParams {
		p.reset()
	}
	for _, p := range t.kernelParams {
		p.reset()
	}
	for _, p := range t.rmaParams {
		p.reset()
	}
	for _, p := range t.wmaParams {
		p.reset()
	}
	for _, p := range t.stdevParams {
		p.reset()
	}
	for _, p := range t.cmfParams {
		p.reset()
	}
	for _, p := range t.emvParams {
		p.reset()
	}
	for _, p := range t.fiParams {
		p.reset()
	}
	for _, p := range t.kvoParams {
		p.reset()
	}
	for _, p := range t.mfiParams {
		p.reset()
	}
	for _, p := range t.nviParams {
		p.reset()
	}
	for _, p := range t.vwapParams {
		p.reset()
	}
	for _, p := range t.accelParams {
		p.reset()
	}
	for _, p := range t.chandelierParams {
		p.reset()
	}
	for _, p := range t.chopParams {
		p.reset()
	}
	for _, p := range t.donchianParams {
		p.reset()
	}
	for _, p := range t.hvParams {
		p.reset()
	}
	for _, p := range t.keltnerParams {
		p.reset()
	}
	for _, p := range t.poParams {
		p.reset()
	}
	for _, p := range t.ulcerParams {
		p.reset()
	}
	for _, p := range t.stochParams {
		p.reset()
	}
	for _, p := range t.slowStochParams {
		p.reset()
	}
	for _, p := range t.stochOscParams {
		p.reset()
	}
	for _, p := range t.williamsParams {
		p.reset()
	}
	for _, p := range t.aoParams {
		p.reset()
	}
	for _, p := range t.chaikinParams {
		p.reset()
	}
	for _, p := range t.elderParams {
		p.reset()
	}
	for _, p := range t.qstickParams {
		p.reset()
	}
	for _, p := range t.crsiParams {
		p.reset()
	}
	for _, p := range t.ehlersFisherParams {
		p.reset()
	}
	for _, p := range t.fisherParams {
		p.reset()
	}
	for _, p := range t.ppoParams {
		p.reset()
	}
	for _, p := range t.rviParams {
		p.reset()
	}
	for _, p := range t.uoParams {
		p.reset()
	}
	for _, p := range t.tdParams {
		p.reset()
	}
	for _, p := range t.ichimokuParams {
		p.reset()
	}
	for _, p := range t.coppockParams {
		p.reset()
	}
	for _, p := range t.stochRsiParams {
		p.reset()
	}
	for _, p := range t.apoParams {
		p.reset()
	}
	for _, p := range t.aroonParams {
		p.reset()
	}
	for _, p := range t.cciParams {
		p.reset()
	}
	for _, p := range t.cfoParams {
		p.reset()
	}
	for _, p := range t.demaParams {
		p.reset()
	}
	for _, p := range t.dpoParams {
		p.reset()
	}
	for _, p := range t.hmaParams {
		p.reset()
	}
	for _, p := range t.kamaParams {
		p.reset()
	}
	for _, p := range t.kstParams {
		p.reset()
	}
	for _, p := range t.massParams {
		p.reset()
	}
	for _, p := range t.mcginleyParams {
		p.reset()
	}
	for _, p := range t.mlsParams {
		p.reset()
	}
	for _, p := range t.mlrParams {
		p.reset()
	}
	for _, p := range t.movingMaxParams {
		p.reset()
	}
	for _, p := range t.movingMinParams {
		p.reset()
	}
	for _, p := range t.movingSumParams {
		p.reset()
	}
	for _, p := range t.pivotParams {
		p.reset()
	}
	for _, p := range t.rocParams {
		p.reset()
	}
	for _, p := range t.slopeParams {
		p.reset()
	}
	for _, p := range t.t3Params {
		p.reset()
	}
	for _, p := range t.temaParams {
		p.reset()
	}
	for _, p := range t.trimaParams {
		p.reset()
	}
	for _, p := range t.trixParams {
		p.reset()
	}
	for _, p := range t.tsiParams {
		p.reset()
	}
	for _, p := range t.vwmaParams {
		p.reset()
	}
	for _, p := range t.stcParams {
		p.reset()
	}
	// AD / VPT 不是指针、也没跟别人共享状态，直接清。
	t.ad.reset()
	t.vpt.reset()
	t.streak.reset()
	t.prings.reset()
	// OBV 不是指针、也没跟别人共享状态，直接清。
	t.obv.reset()
}

// parseFloat 解析币安返回的十进制价格字符串。
//
// 币安的价格是普通十进制（没有指数、没有前导空格），手写解析比
// strconv.ParseFloat 少一层通用处理，并且完全不分配。
func parseFloat(s string) float64 {
	if s == "" {
		return 0
	}
	i := 0
	neg := false
	if s[0] == '-' {
		neg, i = true, 1
	} else if s[0] == '+' {
		i = 1
	}

	var intPart uint64
	digits := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		if digits < 18 {
			intPart = intPart*10 + uint64(c-'0')
		}
		digits++
	}

	var f float64
	switch {
	case i == len(s):
		f = float64(intPart)
	case s[i] == '.':
		frac := 0.0
		scale := 0
		for i++; i < len(s); i++ {
			c := s[i]
			if c < '0' || c > '9' {
				break
			}
			if digits+scale < 18 {
				frac = frac*10 + float64(c-'0')
				scale++
			}
		}
		if i != len(s) || digits+scale > 18 {
			return parseFloatSlow(s)
		}
		div := 1.0
		for j := 0; j < scale; j++ {
			div *= 10
		}
		f = float64(intPart) + frac/div
	default:
		return parseFloatSlow(s)
	}
	if neg {
		return -f
	}
	return f
}

func parseFloatSlow(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}
