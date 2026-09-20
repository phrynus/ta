package main

// emaParam 是一个 (周期, 价格源) 组合的 EMA 运行状态。
//
// EMA 只需保留"上一根的值"，所以状态是常数大小，与 K 线根数无关。旧实现把每一根
// 的 EMA 值都写进 map[string]interface{}：为了能拿到最新一根，1000 根要多花约
// 360 KB（per-bar map + bucket + float64 装箱）。
//
// n / alpha / src 是组合的常数部分，val / ck / init 是随 K 线推进的部分。两者放在
// 一起而不是拆成两层，是因为整份状态要能被别人直接复用：MACD 的快线与慢线就是
// EMA(fast, src) 与 EMA(slow, src)，它用 t.emaCalc 拿到同样这两个实例来推进
// （见 macd.go），于是同一条平滑只跑一遍、内存只占一份。
//
// 全局序号 ck 让滑动完全透明：窗口左移不会改变任何已计算的序号，所以下一次调用
// 只需要从 ck+1 继续算即可，不需要搬运或重算。
type emaParam struct {
	n     int
	alpha float64
	src   string

	val  float64
	ck   int64 // 已计算到的全局序号；-1 表示还没算过
	init bool  // val 是否已经有效
}

func (p *emaParam) reset() {
	p.val = 0
	p.ck = -1
	p.init = false
}

// next 推进到全局序号 g，源值由调用方给出。
//
// 第一个值直接取源值（与 Pine 的 ta.ema 一致），之后按 alpha*src + (1-alpha)*prev
// 递推。收"一个源值"而不是"一根 K 线"，是因为 MACD 的信号线要把 MACD 线当源，
// 那个值不在 K 线上。
func (p *emaParam) next(price float64, g int64) {
	if p.init {
		p.val = p.alpha*price + (1-p.alpha)*p.val
	} else {
		p.val = price
		p.init = true
	}
	p.ck = g
}

// advance 从自己的价格源推进到全局序号 upto（含）。
//
// 起点取 max(ck+1, 窗口第一根的序号)：
//   - 正常增量场景只算新来的那 1 根；
//   - 窗口已经滑过了未计算的区间时（指标被冷落了超过 max 根），
//     就从窗口最早的一根开始补，已累积的结果不重置。
func (p *emaParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	for g := start; g <= upto; g++ {
		p.next(t.bars[t.slot(g)].price(p.src), g)
	}
}

// EMA 返回收盘价（或指定价格源）的指数移动平均。
//
// 默认使用 SrcClose；要指定其他源传第二个参数，例如：
//
//	ema, _ := ta.EMA(25)         // 收盘价
//	ema, _ := ta.EMA(9, SrcOpen) // 开盘价
//
// 首次调用会把窗口内所有历史补齐（与原实现一致）；之后重复调用会从
// 上次算到的全局序号继续，已算过的根不重算，且全程零分配。
func (t *Ta) EMA(n int, src ...string) (float64, error) {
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

	p := t.emaCalc(n, source)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

// emaCalc 取出（或惰性创建）某个 (周期, 价格源) 组合的状态。
//
// 之所以不用 map：map 的键里带字符串，每次查找都要哈希一段字符串，
// 实测 3 个指标查一次要 80 ns；而组合数通常只有个位数，
// 线性扫描几个 int/字符串比较只要几 ns。
func (t *Ta) emaCalc(n int, src string) *emaParam {
	for _, p := range t.emaParams {
		if p.n == n && p.src == src {
			return p
		}
	}
	p := &emaParam{
		n:     n,
		alpha: 2.0 / float64(n+1),
		src:   src,
		ck:    -1,
	}
	t.emaParams = append(t.emaParams, p)
	return p
}
