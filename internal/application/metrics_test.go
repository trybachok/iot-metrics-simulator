package application

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"iot-metrics-simulator/internal/domain"
)

func TestAnalyticsDrainsTasksFromAllMetrics(t *testing.T) {
	var logOutput bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logOutput, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })

	previousValues := make([]float64, domain.AnalysisWindowSize)
	for index := 0; index < len(previousValues); index += 2 {
		previousValues[index] = 25
		previousValues[index+1] = 35
	}

	var savedMetrics []string
	store := testStore(func(
		_ context.Context, metricName string, _ time.Time, _ float64,
	) ([]float64, error) {
		savedMetrics = append(savedMetrics, metricName)
		return previousValues, nil
	})
	service := NewMetricService(store)
	for _, saveError := range []error{
		service.SaveCPU(t.Context(), domain.CPUMetric{CPU: 45}),
		service.SaveRPS(t.Context(), domain.RPSMetric{RPS: 45}),
		service.SaveLatency(
			t.Context(), domain.LatencyMetric{LatencyMS: 45},
		),
		service.SaveMemory(
			t.Context(), domain.MemoryMetric{MemoryPercent: 45},
		),
	} {
		if saveError != nil {
			t.Fatal(saveError)
		}
	}

	metricNames := []string{"cpu", "rps", "latency", "memory"}
	if !slices.Equal(savedMetrics, metricNames) {
		t.Fatalf(
			"в хранилище переданы неверные метрики: %v",
			savedMetrics,
		)
	}
	if logOutput.Len() != 0 {
		t.Fatal("расчет выполнен до запуска горутины")
	}

	go service.RunAnalytics()
	service.StopAnalytics()

	logLines := strings.Split(strings.TrimSpace(logOutput.String()), "\n")
	if len(logLines) != len(metricNames) {
		t.Fatalf("в журнале ожидалось четыре результата: %v", logLines)
	}
	for index, name := range metricNames {
		result := "metric=" + name + " average=30 z_score=3"
		if !strings.Contains(logLines[index], result) {
			t.Errorf(
				"неверный результат расчета: %s",
				logLines[index],
			)
		}
	}
}

func TestFailedSaveDoesNotQueueAnalytics(t *testing.T) {
	saveError := errors.New("ошибка записи")
	store := testStore(func(
		context.Context, string, time.Time, float64,
	) ([]float64, error) {
		return nil, saveError
	})
	service := NewMetricService(store)

	err := service.SaveCPU(t.Context(), domain.CPUMetric{CPU: 45})
	if !errors.Is(err, saveError) || len(service.analysisJobs) != 0 {
		t.Fatalf(
			"получена ошибка %v, задач в канале: %d",
			err, len(service.analysisJobs),
		)
	}
}

type testStore func(
	context.Context, string, time.Time, float64,
) ([]float64, error)

func (store testStore) Append(
	requestContext context.Context,
	metricName string,
	timestamp time.Time,
	value float64,
) ([]float64, error) {
	return store(requestContext, metricName, timestamp, value)
}
