package order_flow_analysis

import "time"

type PanicSignal struct {
	Level        PanicLevel
	Reason       string  // 文本描述
	CVDSlope     float64 // 最近一段 CVD 斜率估计
	OBI          float64 // 当前盘口不平衡
	BuyEma       float64 // 买方 EMA 体积
	SellEma      float64 // 卖方 EMA 体积
	DeltaVolEma  float64 // SellEma - BuyEma
	LastUpdateTs time.Time
}

type PanicLevel int

const (
	PanicNone   PanicLevel = iota
	PanicMild              // 轻微偏空
	PanicStrong            // 强烈抛压（建议停买 / 清死仓）
)
