package application

import (
	"context"
	"errors"
	"testing"

	"iot-metrics-simulator/internal/domain"
)

func TestCalculateResultPreservesWarmupMeasurements(t *testing.T) {
	measurement := Measurement{ID: "1-0", Type: "cpu", Value: 30}
	job := AnalysisJob{Measurement: measurement}
	result := calculateResult(job)
	if result.Measurement != measurement || result.Analysis != nil {
		t.Fatalf("неверный результат до заполнения окна: %+v", result)
	}

	for range 25 {
		job.Previous = append(job.Previous, 10, 20)
	}
	result = calculateResult(job)
	want := AnalysisValues{Average: 15, ZScore: "3", Anomaly: true}
	if result.Measurement != measurement || result.Analysis == nil ||
		*result.Analysis != want {
		t.Fatalf("неверный результат расчета: %+v", result.Analysis)
	}
}

func TestFailedSaveDoesNotQueueAnalytics(t *testing.T) {
	saveError := errors.New("ошибка записи")
	writer := testWriter(func(context.Context, Measurement) (string, error) {
		return "", saveError
	})
	service := NewMetricService(writer, nil, nil)

	err := service.SaveCPU(t.Context(), domain.CPUMetric{CPU: 45})
	if !errors.Is(err, saveError) || len(service.analysisJobs) != 0 {
		t.Fatalf("ошибка %v, задач в канале: %d", err, len(service.analysisJobs))
	}
}

type testWriter func(context.Context, Measurement) (string, error)

func (writer testWriter) SaveMeasurement(
	ctx context.Context, measurement Measurement,
) (string, error) {
	return writer(ctx, measurement)
}
