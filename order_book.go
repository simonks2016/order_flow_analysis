package order_flow_analysis

import "time"

// OrderBook 快照（可只填前 N 档）
type OrderBook struct {
	Bids []Level // 买盘，按价格从高到低
	Asks []Level // 卖盘，按价格从低到高
	Ts   time.Time
}

type Level struct {
	Price float64
	Size  float64
}
