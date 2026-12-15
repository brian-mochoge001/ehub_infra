package services

import "math"

func normalizeMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func safeAdd(a, b float64) float64 {
	return normalizeMoney(a + b)
}

func safeSubtract(a, b float64) float64 {
	return normalizeMoney(a - b)
}
