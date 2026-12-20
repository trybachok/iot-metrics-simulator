package domain

import (
	"errors"
	"math"
)

func validateMetricValue(value, maximum float64) error {
	if math.IsNaN(value) || value < 0 || value > maximum {
		return errors.New("значение метрики вне допустимого диапазона")
	}
	return nil
}
