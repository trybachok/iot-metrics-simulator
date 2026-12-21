package application

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"iot-metrics-simulator/internal/domain"
)

const workerPollInterval = 100 * time.Millisecond

type MetricService struct {
	writer        MeasurementWriter
	analysis      AnalysisStore
	dashboard     DashboardStore
	analysisJobs  chan string
	dashboardJobs chan struct{}
}

func NewMetricService(
	writer MeasurementWriter,
	analysis AnalysisStore,
	dashboard DashboardStore,
) *MetricService {
	return &MetricService{
		writer:        writer,
		analysis:      analysis,
		dashboard:     dashboard,
		analysisJobs:  make(chan string, 128),
		dashboardJobs: make(chan struct{}, 1),
	}
}

func (service *MetricService) SaveCPU(
	ctx context.Context, metric domain.CPUMetric,
) error {
	return service.save(ctx, "cpu", metric.Timestamp, metric.CPU)
}

func (service *MetricService) SaveRPS(
	ctx context.Context, metric domain.RPSMetric,
) error {
	return service.save(ctx, "rps", metric.Timestamp, metric.RPS)
}

func (service *MetricService) SaveLatency(
	ctx context.Context, metric domain.LatencyMetric,
) error {
	return service.save(ctx, "latency", metric.Timestamp, metric.LatencyMS)
}

func (service *MetricService) SaveMemory(
	ctx context.Context, metric domain.MemoryMetric,
) error {
	return service.save(ctx, "memory", metric.Timestamp, metric.MemoryPercent)
}

func (service *MetricService) save(
	ctx context.Context, kind string, timestamp time.Time, value float64,
) error {
	measurement := Measurement{Type: kind, Timestamp: timestamp, Value: value}
	if _, err := service.writer.SaveMeasurement(ctx, measurement); err != nil {
		return err
	}
	select {
	case service.analysisJobs <- kind:
	default:
	}
	return nil
}

func (service *MetricService) RunAnalytics(ctx context.Context) {
	ticker := time.NewTicker(workerPollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case kind := <-service.analysisJobs:
			service.processMeasurement(ctx, kind)
		case <-ticker.C:
			service.processPendingMeasurements(ctx)
		}
	}
}

func (service *MetricService) processPendingMeasurements(ctx context.Context) {
	for ctx.Err() == nil {
		worked := false
		for _, kind := range metricTypes {
			worked = service.processMeasurement(ctx, kind) || worked
		}
		if !worked {
			return
		}
	}
}

func (service *MetricService) processMeasurement(
	ctx context.Context, kind string,
) bool {
	job, found, err := service.analysis.NextForAnalysis(ctx, kind)
	if err != nil {
		slog.ErrorContext(ctx, "Ошибка чтения замера", "error", err)
		return false
	}
	if !found {
		return false
	}

	result := calculateResult(job)
	committed, err := service.analysis.CompleteAnalysis(ctx, result)
	if err != nil {
		slog.ErrorContext(ctx, "Ошибка сохранения расчета", "error", err)
		return false
	}
	if committed {
		logAnalysis(ctx, result)
		select {
		case service.dashboardJobs <- struct{}{}:
		default:
		}
	}
	return true
}

func calculateResult(job AnalysisJob) AnalysisResult {
	result := AnalysisResult{Measurement: job.Measurement}
	analysis, ready := domain.AnalyzeMetric(job.Previous, job.Measurement.Value)
	if ready {
		result.Analysis = &AnalysisValues{
			Average: analysis.Average, Anomaly: analysis.Anomaly,
		}
		if analysis.HasZScore {
			result.Analysis.ZScore = strconv.FormatFloat(
				analysis.ZScore, 'g', -1, 64,
			)
		}
	}
	return result
}

func logAnalysis(ctx context.Context, result AnalysisResult) {
	if result.Analysis == nil {
		return
	}
	analysis := result.Analysis
	fields := []any{"metric", result.Measurement.Type, "average", analysis.Average}
	if analysis.ZScore != "" {
		fields = append(fields, "z_score", analysis.ZScore)
	}
	if analysis.Anomaly {
		slog.WarnContext(ctx, "Обнаружена аномалия", fields...)
		return
	}
	slog.DebugContext(ctx, "Рассчитана статистика замера", fields...)
}

func (service *MetricService) RunDashboardPreparation(ctx context.Context) {
	ticker := time.NewTicker(workerPollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-service.dashboardJobs:
		case <-ticker.C:
		}
		for ctx.Err() == nil && service.prepareNextPoint(ctx) {
		}
	}
}

func (service *MetricService) prepareNextPoint(ctx context.Context) bool {
	id, result, found, err := service.dashboard.NextForPreparation(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Ошибка чтения расчета", "error", err)
		return false
	}
	if !found {
		return false
	}
	point := DashboardPoint{
		Measurement: result.Measurement,
		Analysis:    result.Analysis,
		TimeMillis:  result.Measurement.Timestamp.UnixMilli(),
	}
	if _, err := service.dashboard.SaveDashboardPoint(ctx, id, point); err != nil {
		slog.ErrorContext(ctx, "Ошибка подготовки точки", "error", err)
		return false
	}
	return true
}
