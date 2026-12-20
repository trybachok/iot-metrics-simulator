package analytics

import "time"

type MemoryMetric struct {
	Timestamp     time.Time `json:"timestamp"`
	MemoryPercent float64   `json:"memory_percent"`
}
