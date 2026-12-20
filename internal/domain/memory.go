package domain

import "time"

type MemoryMetric struct {
	Timestamp     time.Time
	MemoryPercent float64
}

func NewMemoryMetric(timestamp time.Time, value float64) (MemoryMetric, error) {
	validationError := validateMetricValue(value, 100)
	if validationError != nil {
		return MemoryMetric{}, validationError
	}
	return MemoryMetric{Timestamp: timestamp, MemoryPercent: value}, nil
}
