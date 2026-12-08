package service

func calculateMetric(op string, a, b int64) *float64 {
	var value float64
	switch op {
	case "sum":
		value = float64(a) + float64(b)
	case "difference":
		value = float64(a) - float64(b)
	case "ratio", "percent":
		if b == 0 { return nil }
		value = float64(a) / float64(b)
		if op == "percent" { value *= 100 }
	default:
		return nil
	}
	return &value
}
