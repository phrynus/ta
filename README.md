# ta — 增量式技术指标库

从 K 线窗口直接取"最新一根"的指标值。99 个指标，每个指标一个文件。

```go
t := New(1000)
t.Load(klines, true)

rsi, _ := t.RSI(14)          // 26.30
macd, _ := t.MACD(12, 26, 9) // macd: -14.26, signal: -9.41, hist: -4.85
```

## 它解决什么问题

实盘里每来一根新 K 线，要把一批指标重算一遍。朴素做法是"每次取最近 N 根重新算"，成本随周期线性增长；这个库的做法是**每根只算新增的那一根**。

代价是每个指标要自己维护一份状态，收益是：

- 一次调用 O(1)（窗口量是 O(周期)，与"看了多少根历史"无关）
- 稳态零分配 —— 全部状态都是定长结构或预先分配好的环形缓冲
- GC 压力小：K 线存在值切片里（`Kline` 不含指针），GC 不会逐根扫描历史；指针只出现在"指标参数组合"那一层，数量是几十个，与 K 线根数无关

## 设计要点

### 定长环形窗口 + 全局序号

K 线存在一个定长环形缓冲里，每根有一个**只增不减**的全局序号 `g`，物理位置是 `g % max`。窗口内任意两根的序号差小于 `max`，所以同一时刻不会互相覆盖。

指标只需要记住"上一步的值"和"算到哪个序号"。于是**滑窗对它完全透明**：窗口左移不会改变任何已经返回过的数值，也不需要搬运历史。

### 每个 (指标, 参数) 组合一份状态

状态按参数组合惰性追加到 `Ta` 上的定长切片里，线性扫描查找（组合数通常是个位数，比哈希快，也少一处 GC 根）。

状态大小与 K 线根数无关。最重的是 Pring 特殊 K（约 21 KB，因为它最长的一条支路要看 530 根之前的价格），最轻的是 OBV/AD/VPT 这类累计量（16–48 字节）。

### 窗口量自带私有环

`SMA` / `WMA` / `KDJ` / `Stochastic` 这类"窗口量"各自维护自己的环形缓冲（`winSum` / `winRing` / `winExt`），槽位同样按全局序号取模定位。好处是**扫描成本只跟指标自己的周期有关**：`KDJ(9)` 每根扫 9 个槽，不是扫 `Ta` 的 1000 根。

代价是指标看不到窗口容量以外的历史 —— 周期大于 `Ta` 的 `max` 时永远攒不满（核回归会把窗口截断到 `max`，见 `kernel.go` 的说明）。

### 指标之间复用状态

同一段计算不跑第二遍：

| 共用关系                                                                                          | 表现                                                      |
| ------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 布林带 / 带宽 / %B / Z-Score 共用 `smaParam` + `stdevParam`                                       | 方差只算一遍；`upper-lower = 4σ`、`%B = (Z+2)/4` 天然成立 |
| `ChandelierExit` / `KeltnerChannel` 共用 `atrParam`                                               | TR 递推只跑一遍                                           |
| `DEMA` / `TEMA` / `TRIX` / `APO` / `STC` / `PPO` / `ElderRay` / `KeltnerChannel` 共用 `emaParams` | 第一级 EMA 就是 `Ta.EMA(n)`，同一份状态                   |
| `HMA` / `CoppockCurve` 共用 `wmaParams`                                                           | 加权和只算一遍                                            |
| `ChaikinOscillator` 复用 `Ta.AD()` 的累计状态                                                     | 两者返回的 AD 字段完全一致                                |
| `StochasticRSI` 用与 `RSI` 相同的 Wilder 递推                                                     | 独立状态，因为要把 RSI 的输出再喂给窗口极值               |
| `AnnualizedHistoricalVolatility` 复用 `HistoricalVolatility`                                      | 只是乘了个年化因子，零额外状态                            |

## 快速开始

这是一个 `main` package（`main.go` 是演示程序），直接在同一 package 内调用：

```go
client := futures.NewClient("", "")
t := New(1000)

klines, err := client.NewKlinesService().
    Symbol("ETHUSDT").Interval("30m").Limit(1000).
    Do(context.Background())
if err != nil {
    return
}
// 第二参 last=true 会丢掉最后一根 —— 它可能还没收盘。
if err := t.Load(klines, true); err != nil {
    return
}

rsi, _ := t.RSI(14)
atr, _ := t.ATR(14)
st, _ := t.SuperTrend(3, 10)
bb, _ := t.BollingerBands(20, 2)

fmt.Println(rsi, atr, st, bb) // 26.3015 12.936 line: 2619.3094, dir: 1 upper: 2657.1932, ...
```

想当库用，把 `package main` 改成你自己的包名即可，代码没有依赖 `main` 的任何东西。

## 使用约定

### 错误

只有两种，都是哨兵错误：

| 错误           | 何时返回                          |
| -------------- | --------------------------------- |
| `errNoData`    | 窗口里一根 K 线都没有             |
| `errBadParams` | 参数非法（周期 < 1，或倍数 <= 0） |

**暖机期不报错。** 窗口里不够算的时候返回 0（少数几个返回 NaN，见下），因为"刚启动时指标还没攒够"是正常状态，不是错误。要判断值是否有效，看窗口长度是否够：

```go
if t.count >= 26 { // 或者自己记着已经喂了多少根
    macd, _ := t.MACD(12, 26, 9)
    _ = macd
}
```

### 价格源

大部分指标默认用收盘价，末尾可以传一个可选的价格源：

```go
t.EMA(25)              // 收盘价
t.EMA(25, SrcOpen)     // 开盘价
t.SMA(20, SrcVolume)   // 成交量
t.MovingSum(20, SrcVolume) // 20 根累计成交量
```

可用常量：`SrcOpen` `SrcHigh` `SrcLow` `SrcClose` `SrcVolume`。

支持价格源的指标：`EMA` `SMA` `WMA` `RMA` `SMMA` `MLR` `MLS` `MovingSum` `MovingMax` `MovingMin` `Slope` `ROC` `RSI` `MACD` `MACDDEMA` `MovingStd`，以及 4 个核回归。

### 增量语义

调用一次就把状态推进到"最新一根"，重复调用只算新增的根：

```go
t.AddKline(ts, o, h, l, c, v)  // 追加一根
rsi, _ := t.RSI(14)            // 只算这一根
```

指标被冷落很久（超过一整个窗口）后再调用时：

- **递推量**（EMA、ATR、RSI、OBV、AD…）接着累加，跳过的根只影响一次增量
- **窗口量**（SMA、WMA、布林带、Stochastic…）清空重来，因为环里留的是"别的根"的值，接着算会错

重来的语义是确定的：从窗口最早一根重新累积，结果与在同一份数据上冷启动一致。

### 重置

```go
t.Reset()            // 清 K 线 + 清全部指标
t.ResetIndicators()  // 只清指标，保留 K 线（回测/重放时用）
```

`ResetIndicators` 的顺序有讲究：共享状态先清，引用它们的指标后清（这样 `reset()` 能把引用重新指回共享实例）。

### 几个返回 NaN / 中性值的特例

| 指标            | 暖机或退化时                    | 说明                                                                       |
| --------------- | ------------------------------- | -------------------------------------------------------------------------- |
| `SuperTrend`    | `Line = NaN`、`Dir = 0`         | 暖机未完成时用 `Dir == 0` + `Line == NaN` 表示"无值"，用 `Valid()` 判断    |
| 4 个核回归      | `NaN`                           | 窗口不足时第一遍取不到值，NaN 顺着两次求和往外传染（用 `math.IsNaN` 判断） |
| `WilliamsR`     | 平窗口时 `NaN`                  | 不做除零兜底（全库唯一在平窗口保留 NaN 的振荡指标）                        |
| `Stochastic` 族 | 平窗口时 `50`                   | 中性值，保证输出有限                                                       |
| `PercentB`      | 带宽为 0 时 `0.5`               | 中性值                                                                     |
| `PO`            | 投影区间退化时 `50`             | 中性值                                                                     |
| `MFI` / `RSI`   | 全平盘时 `50`                   | 中性值                                                                     |
| `VWAP`          | 窗口成交量和为 0 时**沿用前值** | 不记 0；第一个有效窗口之前是 0                                             |
| `VWMA`          | 窗口成交量和为 0 时 `0`         | 不沿用前值（与 `VWAP` 的行为不同）                                         |

## 指标清单

| 家族       | 个数 | 指标                                                                                                                                                                                                                                                                                                 |
| ---------- | ---- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 均线与平滑 | 20   | `EMA` `SMA` `WMA` `RMA` `SMMA` `TRIMA` `VWMA` `HMA` `DEMA` `TEMA` `T3` `KAMA` `McGinleyDynamic` `MLR` `MLS` `MovingSum` `MovingMax` `MovingMin` `Envelope` `EnvelopeEMA`                                                                                                                             |
| 趋势与动量 | 15   | `APO` `MACD` `MACDDEMA` `ROC` `Slope` `DPO` `CFO` `TRIX` `TSI` `CCI` `Aroon` `MassIndex` `KST` `STC` `PringsSpecialK`                                                                                                                                                                                |
| 摆动指标   | 23   | `RSI` `KDJ` `KDJSMA` `Stochastic` `SlowStochastic` `StochasticOscillator` `StochasticRSI` `WilliamsR` `UltimateOscillator` `AwesomeOscillator` `ChaikinOscillator` `ElderRay` `Fisher` `EhlersFisher` `Qstick` `RVI` `PPO` `PVO` `ConnorsRSI` `CoppockCurve` `Streak` `TdSequential` `IchimokuCloud` |
| 波动率     | 17   | `ATR` `TrueRange` `SuperTrend` `MovingStd` `BollingerBands` `BollingerBandWidth` `PercentB` `ZScore` `DonchianChannel` `AccelerationBands` `ChandelierExit` `KeltnerChannel` `CHOP` `HistoricalVolatility` `AnnualizedHistoricalVolatility` `UlcerIndex` `PO`                                        |
| 成交量     | 12   | `OBV` `AD` `MFM` `MFV` `CMF` `EMV` `FI` `KVO` `MFI` `NVI` `VPT` `VWAP`                                                                                                                                                                                                                               |
| 价格派生量 | 5    | `TypicalPrice` `WeightedClose` `BOP` `IBS` `PivotPoint`                                                                                                                                                                                                                                              |
| 核回归     | 4    | `RationalQuadratic` `Gaussian` `Periodic` `LocallyPeriodic`                                                                                                                                                                                                                                          |
| 资产估值   | 3    | `Fv` `Pv` `Npv`（纯函数，不吃 K 线）                                                                                                                                                                                                                                                                 |

合计 **99 个公开指标方法**（`SMMA` 是 `RMA` 的别名，所以下面的输出里两者合占一行）。

## 实测耗时

在 999 根 30 分钟 ETH 行情上，每个指标的**冷启动**成本（即第一次调用、需要把窗口内所有历史补齐的那一次）。单位 µs，每个指标重复 200 次取平均并扣掉 `ResetIndicators` 的基线：

```
── 均线与平滑 ──
  13.09µs  EMA(25)                          2610.3957
 20.999µs  SMA(25)                          2618.4608
200.415µs  WMA(20)                          2602.3202
 14.295µs  RMA(14) / SMMA                   2611.5159
 22.164µs  TRIMA(15)                        2608.8203
  31.88µs  VWMA(20)                         2598.5754
378.111µs  HMA(20)                          2577.3658
  7.086µs  DEMA(20,20)                      2589.1303
 12.101µs  TEMA(20,20,20)                   2576.8081
  22.09µs  T3(5,0.7)                        2580.4644
 39.916µs  KAMA(10,2,30)                    2591.8132
 36.998µs  McGinleyDynamic(14)              2610.4000
 27.037µs  MLR(14)                          2572.1391
 17.064µs  MovingSum(20)                    52258.4500
 56.947µs  MovingMax(20)                    2634.9500
 73.566µs  MovingMin(20)                    2572.9200
 17.195µs  Envelope(20, 20%)                upper: 3135.5070, middle: 2612.9225, lower: 2090.3380
  11.94µs  EnvelopeEMA(20, 20%)             upper: 3127.9105, middle: 2606.5920, lower: 2085.2736

── 趋势与动量 ──
 13.031µs  APO(14,30)                       -13.1078
 11.934µs  MACD(12,26,9)                    macd: -14.2637, signal: -9.4136, hist: -4.8501
 27.029µs  MACDDEMA(12,26,9)                macd: -17.8384, signal: -18.3521, hist: 0.5138
 27.326µs  ROC(9)                           -0.0186
 26.895µs  Slope(14)                        -3.1650
 27.027µs  MLS(14)                          m: -5.171670, b: 2644.5425
 40.168µs  DPO(20)                          -59.0905
 29.866µs  CFO(14)                          0.1964
 17.174µs  TRIX(15)                         -0.0005
 12.076µs  TSI(25,13)                       -39.9620
 32.018µs  CCI(20)                          -124.7907
  579.7µs  Aroon(25)                        up: 4, down: 84
 26.754µs  MassIndex(9,9,25)                26.0729
152.291µs  KST                              kst: -0.1430, signal: -0.0803
146.716µs  STC(23,50,10,3)                  50.0000
493.998µs  PringsSpecialK                   0.6587

── 摆动指标 ──
 33.558µs  RSI(14)                          26.3015
 51.975µs  KDJ(9,3,3)                       K: 25.2611, D: 26.4673, J: 22.8487
102.996µs  KDJSMA(14,3,3,3)                 K: 23.9479, D: 23.1585, J: 25.5267
 81.059µs  Stochastic(10,3)                 K: 8.0557, D: 11.7528
 87.041µs  SlowStochastic(10,3,3)           K: 11.7528, D: 16.0021
  89.62µs  StochasticOscillator(14,3)       K: 19.9893, D: 23.1351
109.356µs  StochasticRSI(14)                0.2885
 81.396µs  WilliamsR(14)                    -80.0107
 76.898µs  UltimateOscillator(7,14,28)      40.2752
 27.026µs  AwesomeOscillator(5,34)          -44.7239
 17.066µs  ChaikinOscillator(3,10)          osc: -39657.6249, ad: 2916973.3556
 22.047µs  ElderRay(13)                     bull: -13.3147, bear: -24.5747
 86.869µs  Fisher(10)                       -1.2174
100.522µs  EhlersFisher(10)                 -1.1789
 21.955µs  Qstick(20)                       -2.9460
119.619µs  RVI(10,4)                        K: -0.3411, D: -0.3246
 17.125µs  PPO(12,26,9)                     line: -0.5463, signal: -0.3599, hist: -0.1864
 17.004µs  PVO(12,26,9)                     line: 10.0550, signal: 11.9800, hist: -1.9250
810.865µs  ConnorsRSI(3,2,100)              26.0052
151.855µs  CoppockCurve(14,11,10)           -3.2619
 17.633µs  Streak                           -3.0000
 51.965µs  TdSequential(4,2,9,13)           buySetup: 1, sellSetup: 0, buyCD: 10, sellCD: 0
341.055µs  IchimokuCloud(9,26,52,26)        tenkan: 2594.2700, kijun: 2615.6550, spanA: 2637.8350, spanB: 2612.1950, chikou: 2577.2000

── 波动率 ──
  17.21µs  ATR(14)                          12.9360
       0s  TrueRange                        11.2600
 46.862µs  SuperTrend(3,10)                 line: 2619.3094, dir: 1
 21.916µs  MovingStd(20)                    22.1354
 46.983µs  BollingerBands(20,2)             upper: 2657.1932, middle: 2612.9225, lower: 2568.6518
 37.021µs  BollingerBandWidth(20,2)         0.0339
 46.991µs  PercentB(20,2)                   0.0965
 41.953µs  ZScore(20)                       -1.6138
 90.068µs  DonchianChannel(20)              upper: 2639.6900, middle: 2601.0000, lower: 2562.3100
 37.052µs  AccelerationBands(20)            upper: 2644.6089, middle: 2612.9225, lower: 2582.9839
118.344µs  ChandelierExit(22,3)             long: 2605.6480, short: 2600.4220
 32.013µs  KeltnerChannel(20,2)             upper: 2632.0286, middle: 2606.5920, lower: 2581.1554
126.916µs  CHOP(14)                         33.9527
 22.184µs  HistoricalVolatility(21)         0.0036
 26.891µs  AnnualizedHV(21,365)             0.0689
 61.799µs  UlcerIndex(14)                   1.4009
103.711µs  PO(14)                           24.1135

── 成交量 ──
 27.069µs  OBV                              500420.7590
   9.86µs  AD                               2916973.3556
  1.011µs  MFM                              -0.3766
       0s  MFV                              -16757.7976
 29.324µs  CMF(20)                          -0.1483
 25.414µs  EMV(14)                          -37228.9806
 13.256µs  FI(13)                           -816167.6628
 21.256µs  KVO(34,55,13)                    kvo: -14437.0368, signal: -12515.3666
 45.281µs  MFI(14)                          13.4588
  13.36µs  NVI(1000)                        1038.0752
  7.232µs  VPT                              25451.9809
 32.028µs  VWAP(14)                         2590.5477

── 价格派生量 ──
       0s  TypicalPrice                     2578.6133
  2.054µs  WeightedClose                    2578.2600
       0s  BOP                              -0.1377
  2.098µs  IBS                              0.3117
 22.046µs  PivotPoint(Standard)             P: 2579.5867, R1-R4: 2584.1533/2589.5567/2594.1233/2598.6900, S1-S4: 2574.1833/2569.6167/2564.2133/2558.8100

── 核回归 ──
 42.132µs  RatQuadKernel(8,1,25)            2610.3186
 51.822µs  GaussKernel(16,25)               2631.4939
 39.865µs  PeriodicKernel(8,100,25)         2615.4779
 32.015µs  LocalPeriodic(8,50,25)           2620.2057

── 资产估值 ──
  4.633µs  Fv(1000, 5%, 10)                 1628.8946
  2.012µs  Pv(1628.89, 5%, 10)              999.9972
  2.109µs  Npv(5%, [-100,30,40,50])         7.6614

6.487193ms  合计（全部指标各一次冷启动）
```

几点读法：

- **这是最坏情况。** 冷启动要补齐 999 根历史；之后的每次调用只处理新增的一根，是常数次运算，量级在**几十到几百纳秒**（`time.Now()` 的分辨率都不够，所以上面只能量冷启动）。
- **`0s` 不是没算**，是"无状态、只读最新一根"的指标（`TrueRange` `MFV` `BOP` `TypicalPrice`），低于计时分辨率。
- **总耗时 6.5 ms** 意味着"启动时把 99 个指标全部预热一遍"的代价可以忽略。
- 耗时与周期强相关的那几个（`Aroon` 579µs、`PringsSpecialK` 494µs、`HMA` 378µs）都是**每根要扫一遍窗口**的指标 —— 极值不可减（`Aroon`）、权重随窗口滑动全变（`HMA`）、12 条支路各自成窗（`PringsSpecialK`）。这是算法本身的 O(n)，不是实现问题。
- `ConnorsRSI` 811µs 是因为百分位那一路每根扫 99 个槽。

## 已知取舍

### 指标口径

几个容易踩坑的口径约定，读数值前先确认：

| 项                  | 本库的口径                                  | 为什么                                                                                                                                               |
| ------------------- | ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| EMA 起头            | 第一个源值                                  | 这样 `Ta.EMA(n)` 与 `DEMA` / `TEMA` / `TRIX` / `PPO` 的第一级 EMA 是**同一条平滑**，能共享状态。代价是头几十根处于暖机期，读数要等数据积累起来才稳定 |
| ATR 平滑            | Wilder                                      | 全库一个 ATR 口径，`ChandelierExit` / `KeltnerChannel` 复用同一个 `atrParam`                                                                         |
| `ROC` / `TRIX` 量纲 | **比率**（`0.02` 表示 2%，不乘 100）        | `KST` / `PringsSpecialK` / `CoppockCurve` 依赖这个量纲                                                                                               |
| `DPO`               | `Close − SMA_n(i−k)`，`k = n/2+1`           | 减的是 **k 根之前**的均线值，所以数值上带一个随趋势漂移的偏移；看零轴穿越和相对高低更有意义                                                          |
| `CFO`               | `(Close − 同期回归拟合值) / Close × 100`    | 拟合值取窗口回归线在**当前一根**上的位置，所以输出是"价格偏离自己趋势线多少"的百分比，绝对值很小                                                     |
| `KVO`               | 高低价混合升降（非双升/双降）的根记 0       | 等价于该根成交量不参与                                                                                                                               |
| `StochasticRSI`     | 输出 0–1                                    | 不是 0–100                                                                                                                                           |
| `PivotPoint`        | `Woodie` / `Fibonacci` 的 `R4`、`S4` 恒为 0 | 这两个口径只给到 R3/S3                                                                                                                               |
| `Aroon`             | 输出**取整**                                | 全库唯一取整的指标；最小值不是 0 而是 `100/n`                                                                                                        |

### STC 在单边行情里输出 50

第二层随机的输入被钉死在 0/100，窗口最高等于最低，于是命中"平窗口取 50"的兜底。这是兜底规则的直接后果，但意味着**强趋势里 STC 没有区分度**，别把 50 当中性信号用。

### 滚动和的浮点漂移

`SMA` / `MovingSum` / 布林带的均值与方差用"进出相抵"的滚动和，每根 O(1)。代价是长期运行后与"重新求一遍窗口和"有极小差异（价格量级 2500、n=25 实测 10 万根差 3e-11，200 万根差 9e-11，比最小价格变动小 9–10 个数量级）。要绝对精确只能每根重扫，这里按 O(1) 取舍。

### Ichimoku 的位移语义

五条线都取**当前一根上能看到的值**：`Conversion` / `Base` 是当前算出的，`SpanA` / `SpanB` 是**画在当前一根上的云带**（由 `lagging` 根之前的计算回读），`Lagging` 是当前收盘价。这样"价格在云上/云下"可以直接比大小，不需要调用方自己对齐位移。

### Pring 特殊 K 的重

12 条支路各自成窗，状态约 21 KB、暖机 724 根。这是指标定义本身决定的（最长一条要看 530 根之前的价格），与 K 线根数无关。`Ta` 的窗口容量至少要到这个量级才谈得上"算得出来"。

## 文件组织

一个指标一个文件（`ema.go`、`kdj.go`、`bollinger_bands.go`…）。共享部分单独成文件：

| 文件                         | 内容                                                         |
| ---------------------------- | ------------------------------------------------------------ |
| `ta.go`                      | `Ta` / `Kline` / 序号模型 / `Load` / `Reset`                 |
| `win.go`                     | `winSum`（滚动和）、`winExt`（窗口极值 + `argMax`/`argMin`） |
| `ring.go`                    | `winRing`（原始值环 + `at` / `percentRank`）                 |
| `ols.go`                     | `winOLS`（窗口一元回归，O(1) 递推）                          |
| `legs.go`                    | `emaLeg` / `atrLeg`（复用共享状态、必要时回退私有副本）      |
| `rma.go` `wma.go` `stdev.go` | RMA / WMA / 移动标准差，既是指标也是底层算子                 |
| `main.go`                    | 演示：拉行情 → 打印全部指标 + 冷启动耗时                     |

## 运行

```
go run .
```

拉不到币安时（网络受限）会自动改用一份**确定性合成行情**，保证任何环境都能跑出完整输出。

中文标签在 GBK 控制台会显示成乱码，先切到 UTF-8：

```
chcp 65001
```
