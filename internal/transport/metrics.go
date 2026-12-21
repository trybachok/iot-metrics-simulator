package transport

import (
	"context"
	"encoding/json"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"iot-metrics-simulator/internal/application"
	"iot-metrics-simulator/internal/domain"
)

const (
	maxMetricBodyBytes = 1024 * 1024
	cpuPath            = "/metrics/cpu"
	rpsPath            = "/metrics/rps"
	latencyPath        = "/metrics/latency"
	memoryPath         = "/metrics/memory"
)

type MetricSavers struct {
	CPU     func(context.Context, domain.CPUMetric) error
	RPS     func(context.Context, domain.RPSMetric) error
	Latency func(context.Context, domain.LatencyMetric) error
	Memory  func(context.Context, domain.MemoryMetric) error
}

func NewRouter(
	openAPIPath string, savers MetricSavers,
	observations application.HTTPObservationWriter,
) (http.Handler, error) {
	schemas, err := loadRequestSchemas(
		openAPIPath, cpuPath, rpsPath, latencyPath, memoryPath,
	)
	if err != nil {
		return nil, err
	}

	router := http.NewServeMux()
	router.HandleFunc("POST "+cpuPath, metricHandler(
		schemas[cpuPath], "cpu", domain.NewCPUMetric, savers.CPU,
		cpuPath, observations,
	))
	router.HandleFunc("POST "+rpsPath, metricHandler(
		schemas[rpsPath], "rps", domain.NewRPSMetric, savers.RPS,
		rpsPath, observations,
	))
	router.HandleFunc("POST "+latencyPath, metricHandler(
		schemas[latencyPath], "latency_ms",
		domain.NewLatencyMetric, savers.Latency, latencyPath, observations,
	))
	router.HandleFunc("POST "+memoryPath, metricHandler(
		schemas[memoryPath], "memory_percent",
		domain.NewMemoryMetric, savers.Memory, memoryPath, observations,
	))
	return router, nil
}

func metricHandler[Metric any](
	requestSchema *openapi3.Schema,
	valueField string,
	newMetric func(time.Time, float64) (Metric, error),
	save func(context.Context, Metric) error,
	route string, observations application.HTTPObservationWriter,
) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		status := http.StatusAccepted
		started := time.Now()
		if observations != nil {
			defer func() {
				recordResponse(request.Context(), observations, route, status, started)
			}()
		}

		contentType := request.Header.Get("Content-Type")
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || mediaType != "application/json" {
			status = http.StatusUnsupportedMediaType
			writeError(
				responseWriter, status,
				"unsupported_media_type",
				"Неподдерживаемый тип данных",
			)
			return
		}

		requestBody := http.MaxBytesReader(
			responseWriter, request.Body, maxMetricBodyBytes,
		)
		timestamp, metricValue, decodeError := decodeMetric(
			requestBody, requestSchema, valueField,
		)
		if decodeError != nil {
			status = http.StatusBadRequest
			writeError(
				responseWriter, status,
				"invalid_metric", "Недопустимый формат",
			)
			return
		}

		metric, validationError := newMetric(timestamp, metricValue)
		if validationError != nil {
			status = http.StatusBadRequest
			writeError(
				responseWriter, status,
				"invalid_metric", "Недопустимый формат",
			)
			return
		}

		saveError := save(request.Context(), metric)
		if saveError != nil {
			slog.Warn(
				"Не удалось сохранить замер",
				"field", valueField, "error", saveError,
			)
			status = http.StatusServiceUnavailable
			writeError(
				responseWriter, status,
				"unavailable", "Сервис временно не доступен",
			)
			return
		}

		responseWriter.WriteHeader(status)
	}
}

func recordResponse(
	requestContext context.Context, writer application.HTTPObservationWriter,
	route string, status int, started time.Time,
) {
	observation := application.HTTPObservation{
		Route: route, Status: status, Duration: time.Since(started),
	}
	ctx, cancel := context.WithTimeout(
		context.WithoutCancel(requestContext), time.Second,
	)
	defer cancel()
	if err := writer.RecordResponse(ctx, observation); err != nil {
		slog.ErrorContext(ctx, "Ошибка записи показателей HTTP", "error", err)
	}
}

type errorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(
	responseWriter http.ResponseWriter,
	status int,
	code, message string,
) {
	responseWriter.Header().Set("Content-Type", "application/json")
	responseWriter.WriteHeader(status)
	response := errorResponse{Code: code, Message: message}
	if err := json.NewEncoder(responseWriter).Encode(response); err != nil {
		slog.Warn(
			"Не удалось отправить HTTP-ответ",
			"status", status, "error", err,
		)
	}
}
