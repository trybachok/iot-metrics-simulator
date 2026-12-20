package domain

import (
	"math"
	"time"
)

type LatencyMetric struct {
	Timestamp time.Time
	LatencyMS float64
}

func NewLatencyMetric(
	timestamp time.Time,
	value float64,
) (LatencyMetric, error) {
	validationError := validateMetricValue(value, math.MaxFloat64)
	if validationError != nil {
		return LatencyMetric{}, validationError
	}
	return LatencyMetric{Timestamp: timestamp, LatencyMS: value}, nil
}
