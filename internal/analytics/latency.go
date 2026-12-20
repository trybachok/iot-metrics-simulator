package analytics

import "time"

type LatencyMetric struct {
	Timestamp time.Time `json:"timestamp"`
	LatencyMS float64   `json:"latency_ms"`
}
