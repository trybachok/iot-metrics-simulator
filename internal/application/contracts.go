package application

import (
	"context"
	"time"
)

var metricTypes = [...]string{"cpu", "rps", "latency", "memory"}

type Measurement struct {
	ID        string
	Type      string
	Timestamp time.Time
	Value     float64
}

type AnalysisJob struct {
	Measurement Measurement
	Previous    []float64
}

type AnalysisValues struct {
	Average float64
	ZScore  string
	Anomaly bool
}

type AnalysisResult struct {
	Measurement Measurement
	Analysis    *AnalysisValues
}

type DashboardPoint struct {
	Measurement Measurement
	Analysis    *AnalysisValues
	TimeMillis  int64
}

type MeasurementWriter interface {
	SaveMeasurement(context.Context, Measurement) (string, error)
}

type AnalysisStore interface {
	NextForAnalysis(context.Context, string) (AnalysisJob, bool, error)
	CompleteAnalysis(context.Context, AnalysisResult) (bool, error)
}

type DashboardStore interface {
	NextForPreparation(context.Context) (string, AnalysisResult, bool, error)
	SaveDashboardPoint(context.Context, string, DashboardPoint) (bool, error)
}

type MetricsBatch struct {
	ID     string
	Points []DashboardPoint
	Counts MetricsCounts
}

type MetricsCounts struct {
	Measurements map[string]MeasurementCounts
	HTTP         map[string]HTTPCounts
}

type MeasurementCounts struct {
	Analyzed  uint64
	Anomalies uint64
}

type HTTPCounts struct {
	Responses  map[int]uint64
	SumSeconds float64
	Buckets    [8]uint64
}

type MetricsBatchStore interface {
	ReserveBatch(context.Context, int) (MetricsBatch, error)
	ConfirmBatch(context.Context, string) error
	ReleaseBatch(context.Context, string) error
}

type HTTPObservation struct {
	Route    string
	Status   int
	Duration time.Duration
}

type HTTPObservationWriter interface {
	RecordResponse(context.Context, HTTPObservation) error
}

func HTTPDurationBounds() [8]float64 {
	return [...]float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.5, 1}
}
