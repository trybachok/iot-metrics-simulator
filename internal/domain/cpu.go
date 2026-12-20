package domain

import "time"

type CPUMetric struct {
	Timestamp time.Time
	CPU       float64
}

func NewCPUMetric(timestamp time.Time, value float64) (CPUMetric, error) {
	validationError := validateMetricValue(value, 100)
	if validationError != nil {
		return CPUMetric{}, validationError
	}
	return CPUMetric{Timestamp: timestamp, CPU: value}, nil
}
