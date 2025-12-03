package order_flow_analysis

import "time"

type Trade struct {
	Ts     time.Time // 成交时间
	Price  float64   // 成交价格
	Volume float64   // 成交数量（base 或 quote，看你习惯）
	Side   Side      // 主动买 / 主动卖
}

type Side int

const (
	SideBuy  Side = iota + 1 // 主动买（taker 是买方）
	SideSell                 // 主动卖（taker 是卖方）
)
