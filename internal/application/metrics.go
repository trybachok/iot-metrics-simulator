package application

import (
	"context"
	"log/slog"
	"time"

	"iot-metrics-simulator/internal/domain"
)

type MetricStore interface {
	Append(context.Context, string, time.Time, float64) ([]float64, error)
}

const analysisQueueSize = 128

type analysisTask struct {
	metricName     string
	value          float64
	previousValues []float64
}

type MetricService struct {
	store        MetricStore
	analysisJobs chan analysisTask
	analysisDone chan struct{}
}

func NewMetricService(store MetricStore) *MetricService {
	return &MetricService{
		store:        store,
		analysisJobs: make(chan analysisTask, analysisQueueSize),
		analysisDone: make(chan struct{}),
	}
}

func (service *MetricService) RunAnalytics() {
	defer close(service.analysisDone)
	for task := range service.analysisJobs {
		analyze(task)
	}
}

// StopAnalytics закрывает канал и ждет обработки задач из него
func (service *MetricService) StopAnalytics() {
	close(service.analysisJobs)
	<-service.analysisDone
}

func (service *MetricService) SaveCPU(
	requestContext context.Context,
	metric domain.CPUMetric,
) error {
	return service.save(requestContext, "cpu", metric.Timestamp, metric.CPU)
}

func (service *MetricService) SaveRPS(
	requestContext context.Context,
	metric domain.RPSMetric,
) error {
	return service.save(requestContext, "rps", metric.Timestamp, metric.RPS)
}

func (service *MetricService) SaveLatency(
	requestContext context.Context,
	metric domain.LatencyMetric,
) error {
	return service.save(
		requestContext, "latency", metric.Timestamp, metric.LatencyMS,
	)
}

func (service *MetricService) SaveMemory(
	requestContext context.Context,
	metric domain.MemoryMetric,
) error {
	return service.save(
		requestContext, "memory", metric.Timestamp,
		metric.MemoryPercent,
	)
}

func (service *MetricService) save(
	requestContext context.Context,
	metricName string,
	timestamp time.Time,
	value float64,
) error {
	previousValues, err := service.store.Append(
		requestContext, metricName, timestamp, value,
	)
	if err != nil {
		return err
	}

	if len(previousValues) == domain.AnalysisWindowSize {
		service.analysisJobs <- analysisTask{
			metricName:     metricName,
			value:          value,
			previousValues: previousValues,
		}
	}
	return nil
}

func analyze(task analysisTask) {
	result, ready := domain.AnalyzeMetric(task.previousValues, task.value)
	if !ready {
		return
	}
	if !result.HasZScore {
		slog.Debug(
			"Рассчитано скользящее среднее",
			"metric", task.metricName, "average", result.Average,
		)
		return
	}
	if result.Anomaly {
		slog.Warn(
			"Обнаружена аномалия",
			"metric", task.metricName, "average", result.Average,
			"z_score", result.ZScore,
		)
		return
	}

	slog.Debug(
		"Рассчитана статистика замера",
		"metric", task.metricName, "average", result.Average,
		"z_score", result.ZScore,
	)
}
