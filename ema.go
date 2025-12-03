package order_flow_analysis

type EMA struct {
	Value       float64
	Alpha       float64 // 0~1，越大越“跟得紧”
	Initialized bool
}

func NewEMA(alpha float64) *EMA {
	if alpha <= 0 {
		alpha = 0.01
	}
	if alpha > 1 {
		alpha = 1
	}
	return &EMA{Alpha: alpha}
}

func (e *EMA) Update(x float64) float64 {
	if !e.Initialized {
		e.Value = x
		e.Initialized = true
		return e.Value
	}
	e.Value = e.Alpha*x + (1-e.Alpha)*e.Value
	return e.Value
}
