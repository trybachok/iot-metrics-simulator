package transport

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"iot-metrics-simulator/internal/application"
)

const (
	batchLimit      = 20000
	openMetricsType = "application/openmetrics-text; version=1.0.0; charset=utf-8"
)

func NewMetricsHandler(store application.MetricsBatchStore) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			writer.Header().Set("Allow", http.MethodGet)
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
		batch, err := store.ReserveBatch(ctx, batchLimit)
		cancel()
		if err != nil {
			releaseMetricsBatch(req.Context(), store, batch.ID)
			http.Error(writer, "Метрики временно недоступны",
				http.StatusServiceUnavailable,
			)
			return
		}
		writer.Header().Set("Content-Type", openMetricsType)
		writer.Header().Set("Cache-Control", "no-store")
		if _, err := writer.Write([]byte(formatMetrics(batch))); err != nil {
			releaseMetricsBatch(req.Context(), store, batch.ID)
			return
		}
		if err := http.NewResponseController(writer).Flush(); err != nil {
			releaseMetricsBatch(req.Context(), store, batch.ID)
			return
		}
		ctx, cancel = context.WithTimeout(
			context.WithoutCancel(req.Context()), time.Second,
		)
		defer cancel()
		if err := store.ConfirmBatch(ctx, batch.ID); err != nil {
			slog.ErrorContext(ctx, "Ошибка подтверждения пачки", "error", err)
		}
	})
}

func releaseMetricsBatch(
	requestContext context.Context, store application.MetricsBatchStore, id string,
) {
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(
		context.WithoutCancel(requestContext), time.Second,
	)
	defer cancel()
	if err := store.ReleaseBatch(ctx, id); err != nil {
		slog.ErrorContext(ctx, "Ошибка освобождения пачки", "error", err)
	}
}

func formatMetrics(batch application.MetricsBatch) string {
	var output strings.Builder
	writeDashboardSeries(&output, batch.Points)
	writeCalculationCounters(&output, batch.Counts.Measurements)
	writeHTTPCounters(&output, batch.Counts.HTTP)
	output.WriteString("# EOF\n")
	return output.String()
}

var dashboardFamilies = [...]struct {
	kind    string
	name    string
	divisor float64
}{
	{"cpu", "iot_cpu_percent", 1},
	{"rps", "iot_input_requests_per_second", 1},
	{"latency", "iot_latency_seconds", 1000},
	{"memory", "iot_memory_percent", 1},
}

func writeDashboardSeries(
	output *strings.Builder, points []application.DashboardPoint,
) {
	for _, family := range dashboardFamilies {
		fmt.Fprintf(output, "# TYPE %s gauge\n", family.name)
		for _, series := range []string{"value", "rolling_average"} {
			for _, point := range points {
				if point.Measurement.Type != family.kind {
					continue
				}
				value := point.Measurement.Value
				if series == "rolling_average" {
					if point.Analysis == nil {
						continue
					}
					value = point.Analysis.Average
				}
				fmt.Fprintf(output, "%s{series=%q} %g %s\n", family.name,
					series, value/family.divisor, openMetricsTime(point.TimeMillis),
				)
			}
		}
	}

	output.WriteString("# TYPE iot_z_score gauge\n")
	for _, family := range dashboardFamilies {
		for _, point := range points {
			if point.Measurement.Type == family.kind && point.Analysis != nil &&
				point.Analysis.ZScore != "" {
				fmt.Fprintf(output, "iot_z_score{metric=%q} %s %s\n", family.kind,
					point.Analysis.ZScore, openMetricsTime(point.TimeMillis),
				)
			}
		}
	}
}

func openMetricsTime(milliseconds int64) string {
	sign := ""
	if milliseconds < 0 {
		sign = "-"
		milliseconds = -milliseconds
	}
	return fmt.Sprintf("%s%d.%03d", sign, milliseconds/1000, milliseconds%1000)
}

func writeCalculationCounters(
	output *strings.Builder, counts map[string]application.MeasurementCounts,
) {
	output.WriteString("# TYPE iot_analyzed_measurements counter\n")
	for _, family := range dashboardFamilies {
		fmt.Fprintf(output, "iot_analyzed_measurements_total{metric=%q} %d\n",
			family.kind, counts[family.kind].Analyzed,
		)
	}
	output.WriteString("# TYPE iot_anomalies counter\n")
	for _, family := range dashboardFamilies {
		fmt.Fprintf(output, "iot_anomalies_total{metric=%q} %d\n",
			family.kind, counts[family.kind].Anomalies,
		)
	}
}

func writeHTTPCounters(
	output *strings.Builder, counts map[string]application.HTTPCounts,
) {
	routes := [...]string{cpuPath, rpsPath, latencyPath, memoryPath}
	output.WriteString("# TYPE iot_http_requests counter\n")
	for _, route := range routes {
		responses := counts[route].Responses
		var codes []int
		for code := range responses {
			codes = append(codes, code)
		}
		sort.Ints(codes)
		for _, code := range codes {
			fmt.Fprintf(output,
				"iot_http_requests_total{route=%q,code=\"%d\"} %d\n",
				route, code, responses[code],
			)
		}
	}

	const name = "iot_http_request_duration_seconds"
	fmt.Fprintf(output, "# TYPE %s histogram\n", name)
	for _, route := range routes {
		metric := counts[route]
		var total uint64
		for _, count := range metric.Responses {
			total += count
		}
		for index, bound := range application.HTTPDurationBounds() {
			fmt.Fprintf(output, "%s_bucket{route=%q,le=\"%g\"} %d\n",
				name, route, bound, metric.Buckets[index],
			)
		}
		fmt.Fprintf(output, "%s_bucket{route=%q,le=\"+Inf\"} %d\n",
			name, route, total,
		)
		fmt.Fprintf(output, "%s_sum{route=%q} %g\n",
			name, route, metric.SumSeconds,
		)
		fmt.Fprintf(output, "%s_count{route=%q} %d\n", name, route, total)
	}
}
