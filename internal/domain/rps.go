package domain

import (
	"math"
	"time"
)

type RPSMetric struct {
	Timestamp time.Time
	RPS       float64
}

func NewRPSMetric(timestamp time.Time, value float64) (RPSMetric, error) {
	validationError := validateMetricValue(value, math.MaxFloat64)
	if validationError != nil {
		return RPSMetric{}, validationError
	}
	return RPSMetric{Timestamp: timestamp, RPS: value}, nil
}
