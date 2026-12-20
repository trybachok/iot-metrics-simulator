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

type MetricService struct {
	store MetricStore
}

func NewMetricService(store MetricStore) *MetricService {
	return &MetricService{store: store}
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

	result, ready := domain.AnalyzeMetric(previousValues, value)
	if !ready {
		return nil
	}
	if !result.HasZScore {
		slog.DebugContext(
			requestContext, "Рассчитано скользящее среднее",
			"metric", metricName, "average", result.Average,
		)
		return nil
	}
	if result.Anomaly {
		slog.WarnContext(
			requestContext, "Обнаружена аномалия",
			"metric", metricName, "average", result.Average,
			"z_score", result.ZScore,
		)
		return nil
	}

	slog.DebugContext(
		requestContext, "Рассчитана статистика замера",
		"metric", metricName, "average", result.Average,
		"z_score", result.ZScore,
	)
	return nil
}
