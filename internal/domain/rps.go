package domain

import "time"

type RPSMetric struct {
	Timestamp time.Time `json:"timestamp"`
	RPS       float64   `json:"rps"`
}
