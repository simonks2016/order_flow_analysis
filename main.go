package order_flow_analysis

import (
	"math"
	"sync"
	"time"
)

type OrderFlowEngine struct {
	// 累计主动买/卖量（从引擎启动以来）
	CumBuy  float64
	CumSell float64
	// Cumulative Volume Delta = CumBuy - CumSell
	CVD float64
	// EMA（按时间滑动的买卖力量）
	buyEMA  *EMA
	sellEMA *EMA
	// 最近一段时间的 CVD 用于估算斜率
	cvdWindow []cvdPoint
	cvdCap    int
	cvdIdx    int
	cvdSize   int
	// 当前盘口不平衡
	OBI float64
	// Panic 检测参数
	// 你可以根据实盘慢慢调
	obiWeak        float64 // e.g. -0.2
	obiStrong      float64 // e.g. -0.4
	emaDeltaWeak   float64 // e.g. sellBuyDelta >= 某值认为偏空
	emaDeltaStrong float64
	emaScale       float64
	cvdSlopeWeak   float64 // CVD 斜率阈值（负方向）
	cvdSlopeStrong float64
	cvdScale       float64 //CVD 斜率标准差
	lastUpdate     time.Time
	// 结构体加锁
	mu sync.RWMutex
}

type cvdPoint struct {
	Ts  time.Time
	CVD float64
}

// NewOrderFlowEngine
// alpha: EMA 平滑系数，比如 0.1 ~ 0.3
// cvdCap: 用多少个 CVD 点估斜率，比如 20~50
func NewOrderFlowEngine(alpha float64, cvdCap int) *OrderFlowEngine {
	if cvdCap <= 0 {
		cvdCap = 50
	}
	return &OrderFlowEngine{
		buyEMA:    NewEMA(alpha),
		sellEMA:   NewEMA(alpha),
		cvdCap:    cvdCap,
		cvdWindow: make([]cvdPoint, cvdCap),

		// 这些阈值要靠实盘慢慢调，先给一组保守默认值
		obiWeak:        -0.2,
		obiStrong:      -0.4,
		emaDeltaWeak:   0.0,  // 卖方 EMA 稍微大于买方
		emaDeltaStrong: 0.02, // 卖方 EMA 显著大于买方（按你 volume 单位调）
		emaScale:       0.2,
		cvdSlopeWeak:   -0.1, // CVD 每秒下降阈值
		cvdSlopeStrong: -0.3,
		cvdScale:       0.2,
	}
}
func (e *OrderFlowEngine) SetObiWeak(weak, strong float64) *OrderFlowEngine {
	e.obiWeak = weak
	e.obiStrong = strong
	return e
}
func (e *OrderFlowEngine) SetEmaDelta(weak, strong float64) *OrderFlowEngine {
	e.emaDeltaWeak = weak
	e.emaDeltaStrong = strong
	return e
}

func (e *OrderFlowEngine) SetCVDSlopeThreshold(weak, strong float64) *OrderFlowEngine {
	e.cvdSlopeWeak = weak
	e.cvdSlopeStrong = strong
	return e
}

// SetEMAScale 设置EMA标准差
func (e *OrderFlowEngine) SetEMAScale(scale float64) *OrderFlowEngine {

	if scale <= 1e-6 {
		scale = 0.01
	}
	e.emaScale = scale
	return e
}

// SetCVDScale 设置斜率标准差
func (e *OrderFlowEngine) SetCVDScale(scale float64) *OrderFlowEngine {
	// 需要拿之前订单数据，然后计算CVD，然后求标准差和归一化
	if scale <= 1e-6 {
		scale = 0.01
	}
	e.cvdScale = scale
	return e
}

// ---------- 内部工具 ----------
// appendCVDPoint 添加CVD 点到数组中
func (e *OrderFlowEngine) appendCVDPoint(ts time.Time, cvd float64) {
	if e.cvdCap == 0 {
		return
	}
	// 假定已经在 Lock 保护下调用（UpdateTrade 内部）
	e.cvdWindow[e.cvdIdx] = cvdPoint{Ts: ts, CVD: cvd}
	if e.cvdSize < e.cvdCap {
		e.cvdSize++
	}
	e.cvdIdx = (e.cvdIdx + 1) % e.cvdCap
}

// estimateCVDSlope 计算趋势力度
func (e *OrderFlowEngine) estimateCVDSlope() float64 {
	if e.cvdSize < 2 {
		return 0
	}

	lastIdx := (e.cvdIdx - 1 + e.cvdCap) % e.cvdCap
	firstIdx := (e.cvdIdx - e.cvdSize + e.cvdCap) % e.cvdCap

	first := e.cvdWindow[firstIdx]
	last := e.cvdWindow[lastIdx]

	dt := last.Ts.Sub(first.Ts).Seconds()
	if dt <= 0 {
		return 0
	}
	return (last.CVD - first.CVD) / dt
}

// GetCVD 获取当前累计 CVD（CumBuy - CumSell）
func (e *OrderFlowEngine) GetCVD() float64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.CVD
}

func (e *OrderFlowEngine) GetCVDSlope() float64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.estimateCVDSlope()
}

// GetCumBuySell 获取累计主动成交力量
func (e *OrderFlowEngine) GetCumBuySell() (buy, sell float64) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.CumBuy, e.CumSell
}

// GetBuySellEMA 获取买卖EMA
func (e *OrderFlowEngine) GetBuySellEMA() (buy, sell float64) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.buyEMA.Value, e.sellEMA.Value
}

// GetOBI 获取OBI
func (e *OrderFlowEngine) GetOBI() float64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.OBI
}

// DetectPanic 根据当前订单流状态评估是否进入 PANIC 区间
func (e *OrderFlowEngine) DetectPanic() PanicSignal {
	e.mu.RLock()
	defer e.mu.RUnlock()

	buyE, sellE := e.buyEMA.Value, e.sellEMA.Value
	deltaVol := sellE - buyE
	cvdSlope := e.estimateCVDSlope()

	level := PanicNone
	reason := "normal"

	if e.OBI <= e.obiStrong && deltaVol >= e.emaDeltaStrong && cvdSlope <= e.cvdSlopeStrong {
		level = PanicStrong
		reason = "strong panic: heavy sell EMA, deep negative OBI, steep CVD down"
	} else if e.OBI <= e.obiWeak && deltaVol >= e.emaDeltaWeak && cvdSlope <= e.cvdSlopeWeak {
		level = PanicMild
		reason = "mild panic: sell side dominant, negative OBI, CVD drifting down"
	}

	return PanicSignal{
		Level:        level,
		Reason:       reason,
		CVDSlope:     cvdSlope,
		OBI:          e.OBI,
		BuyEma:       buyE,
		SellEma:      sellE,
		DeltaVolEma:  deltaVol,
		LastUpdateTs: e.lastUpdate,
	}
}

// IsBearish 判断是否当前偏空
func (e *OrderFlowEngine) IsBearish() bool {
	ps := e.DetectPanic()
	return ps.Level != PanicNone && ps.CVDSlope < 0
}

// IsBullish 是否当前偏多
func (e *OrderFlowEngine) IsBullish() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()

	buyE, sellE := e.buyEMA.Value, e.sellEMA.Value
	return buyE > sellE && e.OBI > 0 && e.estimateCVDSlope() > 0
}

// UpdateTrade 输入订单流信息
func (e *OrderFlowEngine) UpdateTrade(trade Trade) {
	if trade.Volume <= 0 {
		return
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	switch trade.Side {
	case SideBuy:
		e.CumBuy += trade.Volume
	case SideSell:
		e.CumSell += trade.Volume
	default:
		return
	}

	e.CVD = e.CumBuy - e.CumSell

	var buyVol, sellVol float64
	if trade.Side == SideBuy {
		buyVol = trade.Volume
	} else {
		sellVol = trade.Volume
	}

	e.buyEMA.Update(buyVol)
	e.sellEMA.Update(sellVol)

	e.appendCVDPoint(trade.Ts, e.CVD)
	e.lastUpdate = trade.Ts
}

// UpdateOrderBook 盘口深度快照，用于计算 OBI
func (e *OrderFlowEngine) UpdateOrderBook(book OrderBook, topN int) {
	if topN <= 0 {
		topN = 5
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	var bidSize, askSize float64
	for i := 0; i < len(book.Bids) && i < topN; i++ {
		bidSize += book.Bids[i].Size
	}
	for i := 0; i < len(book.Asks) && i < topN; i++ {
		askSize += book.Asks[i].Size
	}

	den := bidSize + askSize
	if den <= 0 {
		e.OBI = 0
	} else {
		e.OBI = (bidSize - askSize) / den
	}
	e.lastUpdate = book.Ts
}

// GetConfidence 将订单流数据转化成置信因子，然后去衡量市场
func (e *OrderFlowEngine) GetConfidence() float64 {
	// 1. CVD slope 归一化
	cvd := e.GetCVDSlope()
	cvd = cvd / e.cvdScale // scale factor
	cvd = math.Max(-1, math.Min(1, cvd))

	// 2. EMA 买卖差归一化
	buy, sell := e.GetBuySellEMA()
	emaDelta := buy - sell
	emaDelta = emaDelta / e.emaScale // scale factor
	emaDelta = math.Max(-1, math.Min(1, emaDelta))

	// 3. OBI 直接用
	obi := e.GetOBI() // already in [-1,1]

	// 4. CumBuy-Sell 归一化
	cb, cs := e.GetCumBuySell()
	delta := cb - cs
	deltaNorm := delta / (math.Abs(delta) + 1) // [-1,1]

	// 最终置信度加权求和
	return 0.4*cvd + 0.3*emaDelta + 0.2*obi + 0.1*deltaNorm
}
