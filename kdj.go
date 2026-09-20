package main

import "fmt"

// KDJValue 是一根 K 线的 KDJ 取值。
//
// 按值返回（而不是 *KDJValue）：指针版本每次调用都要在多处堆上分配一个
// 24 B 的对象并装箱进 interface{}；值版本可以完全留在栈/寄存器里。
type KDJValue struct {
	K float64
	D float64
	J float64
}

func (v KDJValue) String() string {
	return fmt.Sprintf("K: %.4f, D: %.4f, J: %.4f", v.K, v.D, v.J)
}

// kdjKey 用 (RSV 周期, K 平滑, D 平滑) 定位一个状态。
// 与 EMA 同理，组合数是常数级，线性扫描比 map 快。
type kdjKey struct {
	rsv, k, d int
}

// kdjParam 是一个具体参数组合的 KDJ 运行状态。
//
// 状态是常数大小，与 K 线根数无关：
//
//	ring  2 × rsv × 8 B   ← 唯一的 O(rsv) 部分，rsv=9 时 144 B
//	其余  ~48 B
//
// 对比旧实现：每次调用 newKDJCalc 要分配 2 个切片，push 用 [1:] 滑动导致
// append 反复扩容（实测每 116 次 push 产生 26 次分配 / 3616 B），
// 且每根 K 线还要把 KDJValue 装箱进 map。
type kdjParam struct {
	rsv, k, d int

	// ring 是 RSV 窗口。槽位按全局序号取模定位：
	// 窗口内任意两根的序号差 < max，因此同一时刻不会有冲突。
	highs []float64
	lows  []float64
	// filled 记录 ring 里已经写过多少根（上限 rsv）。
	filled int

	prevK, prevD float64
	init         bool
	ck           int64 // 已计算到的全局序号；-1 表示未计算
	last         KDJValue
}

func newKDJParam(rsv, k, d int) *kdjParam {
	return &kdjParam{
		rsv:   rsv,
		k:     k,
		d:     d,
		highs: make([]float64, rsv),
		lows:  make([]float64, rsv),
		ck:    -1,
	}
}

func (p *kdjParam) reset() {
	p.filled = 0
	p.prevK, p.prevD = 0, 0
	p.init = false
	p.ck = -1
	p.last = KDJValue{}
	clear(p.highs)
	clear(p.lows)
}

// advance 把状态推进到全局序号 upto（含）。
//
// 每根只需要把 High/Low 写进环形窗口、扫描 rsv 个槽求极值，再走一次
// K/D 递推，全程零分配。滑动对它是透明的——全局序号只增不减，
// 已经算过的根永远不需要重算。
func (p *kdjParam) advance(t *Ta, upto int64) {
	start := p.ck + 1
	if start < t.base {
		start = t.base
	}
	rsv := int64(p.rsv)

	for g := start; g <= upto; g++ {
		k := &t.bars[t.slot(g)]
		slot := int(g % rsv)
		p.highs[slot] = k.High
		p.lows[slot] = k.Low
		if p.filled < p.rsv {
			p.filled++
		}

		// 窗口没攒满 rsv 根时 RSV 记 0（与原实现一致）。
		var rsvVal float64
		if p.filled >= p.rsv {
			hi, lo := p.highs[0], p.lows[0]
			for i := 1; i < p.rsv; i++ {
				if p.highs[i] > hi {
					hi = p.highs[i]
				}
				if p.lows[i] < lo {
					lo = p.lows[i]
				}
			}
			if hi > lo {
				rsvVal = (k.Close - lo) / (hi - lo) * 100
			}
		}

		var kk, dd float64
		if !p.init {
			kk = rsvVal / float64(p.k)
			dd = kk / float64(p.d)
			p.init = true
		} else {
			kk = (float64(p.k-1)*p.prevK + rsvVal) / float64(p.k)
			dd = (float64(p.d-1)*p.prevD + kk) / float64(p.d)
		}
		p.prevK, p.prevD = kk, dd
		p.last = KDJValue{K: kk, D: dd, J: 3*kk - 2*dd}
	}
	p.ck = upto
}

// KDJ 返回最新一根 K 线的 KDJ。
//
// 典型用法是经典参数 ta.KDJ(9, 3, 3)。
// 首次调用会把窗口内所有历史补齐（与原实现一致）；之后重复调用从上次
// 算到的全局序号继续，只对新增的根做 O(rsv) 滑动极值 + 递推，零分配。
func (t *Ta) KDJ(rsv, k, d int) (KDJValue, error) {
	if rsv < 1 || k < 1 || d < 1 {
		return KDJValue{}, errBadParams
	}
	if t.count == 0 {
		return KDJValue{}, errNoData
	}

	p := t.kdjParam(kdjKey{rsv: rsv, k: k, d: d})
	if p.ck < t.g {
		p.advance(t, t.g)
	}
	return p.last, nil
}

// kdjParam 取出（或惰性创建）某个参数组合的状态。
func (t *Ta) kdjParam(key kdjKey) *kdjParam {
	for _, p := range t.kdjParams {
		if p.rsv == key.rsv && p.k == key.k && p.d == key.d {
			return p
		}
	}
	p := newKDJParam(key.rsv, key.k, key.d)
	t.kdjParams = append(t.kdjParams, p)
	return p
}
