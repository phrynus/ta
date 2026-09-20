package main

import "fmt"

// TdSequentialValue 是一根 K 线的 TD Sequential 取值。
//
// 四个字段就是 cinar 的四条输出线：BuySetup ∈ [0,9]、SellSetup ∈ [-9,0]、
// BuyCountdown ∈ [0,13]、SellCountdown ∈ [0,13]。都为 0 表示当前没有计数。
type TdSequentialValue struct {
	BuySetup      int
	SellSetup     int
	BuyCountdown  int
	SellCountdown int
}

func (v TdSequentialValue) String() string {
	return fmt.Sprintf("buySetup: %d, sellSetup: %d, buyCD: %d, sellCD: %d",
		v.BuySetup, v.SellSetup, v.BuyCountdown, v.SellCountdown)
}

// tdParam 是一个具体参数组合的 TD Sequential 运行状态。
//
// Setup 判定（收盘价与 lookback 根之前比较，计数饱和在 ±setupPeriod）：
//
//	Close < Close[lookback] → setup 递增（若当前为负则重置为 +1）
//	Close > Close[lookback] → setup 递减（若当前为正则重置为 -1）
//	否则                    → setup 归 0
//
// Countdown 判定（setup 达到 ±setupPeriod 才开启，开启时清掉反方向计数；
// 计数达到 countdownPeriod 后归 0 并退出该方向）：
//
//	Buy  → Close <= Close[countdownLookback]
//	Sell → Close >= Close[countdownLookback]
//
// 与 cinar 的 momentum.TdSequential 一致（默认 lookback=4、countdownLookback=2、
// setupPeriod=9、countdownPeriod=13）。
//
// 状态是 O(lookback + countdownLookback)：两个 winRing 加几个计数器，
// 与 K 线根数无关。
type tdParam struct {
	lookback, countdownLookback  int
	setupPeriod, countdownPeriod int

	setupRing winRing
	cdRing    winRing

	setup int // 正为买方 setup、负为卖方 setup

	buyCDActive  bool
	sellCDActive bool
	buyCD        int
	sellCD       int

	val TdSequentialValue
	ck  int64
}

func newTDParam(lookback, countdownLookback, setupPeriod, countdownPeriod int) *tdParam {
	return &tdParam{
		lookback:          lookback,
		countdownLookback: countdownLookback,
		setupPeriod:       setupPeriod,
		countdownPeriod:   countdownPeriod,
		setupRing:         newWinRing(lookback + 1),
		cdRing:            newWinRing(countdownLookback + 1),
		ck:                -1,
	}
}

func (p *tdParam) reset() {
	p.setupRing.reset()
	p.cdRing.reset()
	p.setup = 0
	p.buyCDActive, p.sellCDActive = false, false
	p.buyCD, p.sellCD = 0, 0
	p.val = TdSequentialValue{}
	p.ck = -1
}

func (p *tdParam) bar(t *Ta, g int64) {
	close := t.bars[t.slot(g)].Close

	if !p.setupRing.ready() {
		// 前 lookback 根没有可比较的历史，四条线都记 0（cinar 也是输出 0）。
		p.setupRing.push(close, g)
		p.cdRing.push(close, g)
		p.val = TdSequentialValue{}
		p.ck = g
		return
	}

	ref := p.setupRing.at(g, p.lookback)
	switch {
	case close < ref:
		if p.setup < 0 {
			p.setup = 1
		} else if p.setup < p.setupPeriod {
			p.setup++
		}
	case close > ref:
		if p.setup > 0 {
			p.setup = -1
		} else if p.setup > -p.setupPeriod {
			p.setup--
		}
	default:
		p.setup = 0
	}
	p.setupRing.push(close, g)

	// setup 刚走完，开启对应方向的 countdown（并清掉反方向）。
	if p.setup == p.setupPeriod {
		p.buyCDActive, p.sellCDActive = true, false
		p.buyCD, p.sellCD = 0, 0
	} else if p.setup == -p.setupPeriod {
		p.sellCDActive, p.buyCDActive = true, false
		p.sellCD, p.buyCD = 0, 0
	}

	cdRef := p.cdRing.at(g, p.countdownLookback)
	if p.buyCDActive && close <= cdRef {
		p.buyCD++
		if p.buyCD >= p.countdownPeriod {
			p.buyCD, p.buyCDActive = 0, false
		}
	}
	if p.sellCDActive && close >= cdRef {
		p.sellCD++
		if p.sellCD >= p.countdownPeriod {
			p.sellCD, p.sellCDActive = 0, false
		}
	}
	p.cdRing.push(close, g)

	p.val = TdSequentialValue{
		BuySetup:      max(p.setup, 0),
		SellSetup:     min(p.setup, 0),
		BuyCountdown:  p.buyCD,
		SellCountdown: p.sellCD,
	}
	p.ck = g
}

func (p *tdParam) advance(t *Ta, upto int64) {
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

// TdSequential 返回最新一根 K 线的 TD Sequential 四条计数线。
//
// 对应 cinar 的 momentum.TdSequential（默认 4 / 2 / 9 / 13）。
// 典型用法 ta.TdSequential(4, 2, 9, 13)。
//
// 语义：Setup 计数走到 ±9 表示"这一段趋势已经走了 9 根"，是**衰竭**的提示；
// Countdown 走到 13 是更强的衰竭确认。它不是入场信号，而是"该准备反向"的
// 计时器 —— 单独用它做交易胜率不高，通常要配合价格形态或别的指标。
//
// 首次调用会把窗口内能算的历史一次补齐；之后重复调用从上次算到的全局序号继续，
// 全程零分配。窗口内不足 lookback+1 根时四条线都是 0，不报错。
func (t *Ta) TdSequential(lookback, countdownLookback, setupPeriod, countdownPeriod int) (TdSequentialValue, error) {
	if lookback < 1 || countdownLookback < 1 || setupPeriod < 1 || countdownPeriod < 1 {
		return TdSequentialValue{}, errBadParams
	}
	if t.count == 0 {
		return TdSequentialValue{}, errNoData
	}

	p := t.tdParam(lookback, countdownLookback, setupPeriod, countdownPeriod)
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.val, nil
}

func (t *Ta) tdParam(lookback, countdownLookback, setupPeriod, countdownPeriod int) *tdParam {
	for _, p := range t.tdParams {
		if p.lookback == lookback && p.countdownLookback == countdownLookback &&
			p.setupPeriod == setupPeriod && p.countdownPeriod == countdownPeriod {
			return p
		}
	}
	p := newTDParam(lookback, countdownLookback, setupPeriod, countdownPeriod)
	t.tdParams = append(t.tdParams, p)
	return p
}
