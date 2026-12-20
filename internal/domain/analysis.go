package domain

import "math"

const AnalysisWindowSize = 50

type MetricAnalysis struct {
	Average   float64
	ZScore    float64
	HasZScore bool
	Anomaly   bool
}

func AnalyzeMetric(
	previousValues []float64,
	newValue float64,
) (MetricAnalysis, bool) {
	if len(previousValues) != AnalysisWindowSize {
		return MetricAnalysis{}, false
	}

	minimum, maximum := previousValues[0], previousValues[0]
	for _, value := range previousValues {
		minimum = min(minimum, value)
		maximum = max(maximum, value)
	}
	if minimum == maximum {
		return MetricAnalysis{Average: minimum}, true
	}

	// Вычисляет наибольшую степень двойки,
	// не превышающую максимум замеров (для защиты от переполнения)
	_, exponent := math.Frexp(maximum)
	scale := math.Ldexp(1, exponent-1)
	sum := 0.0
	for _, value := range previousValues {
		sum += value / scale
	}
	scaledAverage := min(sum/AnalysisWindowSize, maximum/scale)
	result := MetricAnalysis{Average: scaledAverage * scale}

	squaredDifferenceSum := 0.0
	for _, value := range previousValues {
		difference := value/scale - scaledAverage
		squaredDifferenceSum += difference * difference
	}
	scaledDeviation := math.Sqrt(squaredDifferenceSum / AnalysisWindowSize)
	if scaledDeviation == 0 {
		return result, true
	}

	result.ZScore = (newValue/scale - scaledAverage) / scaledDeviation
	result.HasZScore = true
	result.Anomaly = math.Abs(result.ZScore) > 2
	return result, true
}
