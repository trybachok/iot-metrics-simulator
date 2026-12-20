package domain

import (
	"math"
	"testing"
)

func TestAnalyzeMetricUsesPreviousWindow(t *testing.T) {
	previousValues := alternatingWindow(25, 35)
	for _, testCase := range []struct {
		newValue float64
		zScore   float64
		anomaly  bool
	}{
		{45, 3, true},
		{15, -3, true},
		{40, 2, false},
		{20, -2, false},
	} {
		result, ready := AnalyzeMetric(
			previousValues, testCase.newValue,
		)
		if !ready || !result.HasZScore || result.Average != 30 ||
			result.ZScore != testCase.zScore ||
			result.Anomaly != testCase.anomaly {
			t.Errorf(
				"новый замер %v: неверный результат %+v",
				testCase.newValue, result,
			)
		}
	}
}

func TestAnalyzeMetricHandlesInsufficientAndConstantHistory(t *testing.T) {
	previousValues := alternatingWindow(30, 30)
	_, ready := AnalyzeMetric(previousValues[:AnalysisWindowSize-1], 40)
	if ready {
		t.Fatal("расчет выполнен до заполнения окна")
	}
	result, ready := AnalyzeMetric(previousValues, 40)
	if !ready || result.Average != 30 ||
		result.HasZScore || result.Anomaly {
		t.Fatalf(
			"для постоянного ряда ожидалось только среднее, "+
				"получено %+v",
			result,
		)
	}
}

func TestAnalyzeMetricHandlesExtremeValues(t *testing.T) {
	result, ready := AnalyzeMetric(
		alternatingWindow(0, math.MaxFloat64),
		math.MaxFloat64,
	)
	if !ready || !result.HasZScore ||
		result.Average != math.MaxFloat64/2 || result.ZScore != 1 {
		t.Fatalf("неверный результат для больших значений: %+v", result)
	}

	smallest := math.SmallestNonzeroFloat64
	result, ready = AnalyzeMetric(
		alternatingWindow(0, 2*smallest), 3*smallest,
	)
	if !ready || !result.HasZScore || result.Average != smallest ||
		result.ZScore != 2 || result.Anomaly {
		t.Fatalf("неверный результат для малых значений: %+v", result)
	}
}

func alternatingWindow(first, second float64) []float64 {
	values := make([]float64, AnalysisWindowSize)
	for index := 0; index < len(values); index += 2 {
		values[index] = first
		values[index+1] = second
	}
	return values
}
