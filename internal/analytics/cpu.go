package analytics

import "time"

type CPUMetric struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
}
