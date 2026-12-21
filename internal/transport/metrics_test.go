package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"iot-metrics-simulator/internal/domain"
)

const testOpenAPIPath = "../../openapi.yaml"

func TestMetricRoutesSaveValidatedValues(t *testing.T) {
	timestamp := time.Date(2026, time.December, 20, 9, 0, 0, 0, time.UTC)
	var cpu domain.CPUMetric
	var rps domain.RPSMetric
	var latency domain.LatencyMetric
	var memory domain.MemoryMetric

	handler := newTestRouter(t, MetricSavers{
		CPU:     recordMetric(&cpu),
		RPS:     recordMetric(&rps),
		Latency: recordMetric(&latency),
		Memory:  recordMetric(&memory),
	})
	for _, testCase := range []struct {
		path  string
		value string
	}{
		{"/metrics/cpu", `"cpu":0`},
		{"/metrics/rps", `"rps":310.5`},
		{"/metrics/latency", `"latency_ms":24.7`},
		{"/metrics/memory", `"memory_percent":100`},
	} {
		body := `{"timestamp":"2026-12-20t12:00:00+03:00",` +
			testCase.value + `}`
		request := httptest.NewRequest(
			http.MethodPost, testCase.path, strings.NewReader(body),
		)
		request.Header.Set(
			"Content-Type", "application/json; charset=utf-8",
		)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		if response.Code != http.StatusAccepted ||
			response.Body.Len() != 0 {
			t.Fatalf(
				"%s: получен статус %d с телом %q, "+
					"ожидался 202 без тела",
				testCase.path, response.Code, response.Body,
			)
		}
	}

	expectedLatency := domain.LatencyMetric{
		Timestamp: timestamp,
		LatencyMS: 24.7,
	}
	expectedMemory := domain.MemoryMetric{
		Timestamp:     timestamp,
		MemoryPercent: 100,
	}
	if cpu != (domain.CPUMetric{Timestamp: timestamp, CPU: 0}) ||
		rps != (domain.RPSMetric{Timestamp: timestamp, RPS: 310.5}) ||
		latency != expectedLatency ||
		memory != expectedMemory {
		t.Fatalf(
			"сохранены неверные замеры: %+v %+v %+v %+v",
			cpu, rps, latency, memory,
		)
	}
}

func TestCPURejectsInvalidRequests(t *testing.T) {
	validBody := `{"timestamp":"2026-12-20T12:00:00Z","cpu":50}`
	for _, testCase := range []struct {
		name        string
		contentType string
		body        string
		status      int
		code        string
	}{
		{
			"отсутствует Content-Type", "",
			validBody, 415, "unsupported_media_type",
		},
		{
			"неверный Content-Type", "text/plain",
			validBody, 415, "unsupported_media_type",
		},
		{
			"отсутствует значение", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z"}`,
			400, "invalid_metric",
		},
		{
			"значение null", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z","cpu":null}`,
			400, "invalid_metric",
		},
		{
			"строка вместо числа", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z","cpu":"50"}`,
			400, "invalid_metric",
		},
		{
			"значение вне диапазона", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z","cpu":101}`,
			400, "invalid_metric",
		},
		{
			"несуществующая дата", "application/json",
			`{"timestamp":"2026-02-30T12:00:00Z","cpu":50}`,
			400, "invalid_metric",
		},
		{
			"часы из одной цифры", "application/json",
			`{"timestamp":"2026-12-20T1:00:00Z","cpu":50}`,
			400, "invalid_metric",
		},
		{
			"запятая в долях секунды", "application/json",
			`{"timestamp":"2026-12-20T12:00:00,1Z","cpu":50}`,
			400, "invalid_metric",
		},
		{
			"отсутствует часовой пояс", "application/json",
			`{"timestamp":"2026-12-20T12:00:00","cpu":50}`,
			400, "invalid_metric",
		},
		{
			"недопустимое смещение времени", "application/json",
			`{"timestamp":"2026-12-20T12:00:00+24:00","cpu":50}`,
			400, "invalid_metric",
		},
		{
			"неизвестный ключ", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z","CPU":50}`,
			400, "invalid_metric",
		},
		{
			"лишнее поле", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z",` +
				`"cpu":50,"rps":100}`,
			400, "invalid_metric",
		},
		{
			"повторный ключ", "application/json",
			`{"timestamp":"2026-12-20T12:00:00Z",` +
				`"cpu":50,"cpu":60}`,
			400, "invalid_metric",
		},
		{
			"лишние данные после замера", "application/json",
			validBody + ` {}`, 400, "invalid_metric",
		},
		{
			"превышен размер тела", "application/json",
			validBody + strings.Repeat(" ", maxMetricBodyBytes),
			400, "invalid_metric",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			rejectSave := func(
				context.Context, domain.CPUMetric,
			) error {
				t.Fatal(
					"некорректный замер передан " +
						"в хранилище",
				)
				return nil
			}
			handler := newTestRouter(
				t, MetricSavers{CPU: rejectSave},
			)
			request := httptest.NewRequest(
				http.MethodPost, "/metrics/cpu",
				strings.NewReader(testCase.body),
			)
			request.Header.Set("Content-Type", testCase.contentType)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			expectedCode := `"code":"` + testCase.code + `"`
			contentType := response.Header().Get("Content-Type")
			body := response.Body.String()
			if response.Code != testCase.status ||
				contentType != "application/json" ||
				!strings.Contains(body, expectedCode) {
				t.Fatalf(
					"статус %d, тело %q, "+
						"ожидался статус %d с кодом %s",
					response.Code, body,
					testCase.status, testCase.code,
				)
			}
		})
	}
}

func TestCPUReportsStorageFailure(t *testing.T) {
	failSave := func(context.Context, domain.CPUMetric) error {
		return errors.New("внутренняя ошибка хранилища")
	}
	handler := newTestRouter(t, MetricSavers{CPU: failSave})
	body := `{"timestamp":"2026-12-20T12:00:00Z","cpu":50}`
	request := httptest.NewRequest(
		http.MethodPost, "/metrics/cpu", strings.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	expectedBody := `{"code":"unavailable",` +
		`"message":"Сервис временно не доступен"}` + "\n"
	if response.Code != http.StatusServiceUnavailable ||
		response.Body.String() != expectedBody {
		t.Fatalf(
			"получен статус %d с телом %q, "+
				"ожидался 503 с кодом unavailable",
			response.Code, response.Body,
		)
	}
}

func TestRouterUsesSchemaLoadedAtStartup(t *testing.T) {
	openAPIDocument, err := os.ReadFile(testOpenAPIPath)
	if err != nil {
		t.Fatal(err)
	}
	updatedDocument := strings.Replace(
		string(openAPIDocument), "maximum: 100", "maximum: 80", 1,
	)
	openAPIPath := filepath.Join(t.TempDir(), "openapi.yaml")
	err = os.WriteFile(openAPIPath, []byte(updatedDocument), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	var savedMetric domain.CPUMetric
	handler, err := NewRouter(
		openAPIPath, MetricSavers{CPU: recordMetric(&savedMetric)},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(openAPIPath); err != nil {
		t.Fatal(err)
	}

	body := `{"timestamp":"2026-12-20T12:00:00Z","cpu":90}`
	request := httptest.NewRequest(
		http.MethodPost, "/metrics/cpu", strings.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest ||
		!savedMetric.Timestamp.IsZero() {
		t.Fatalf(
			"получен статус %d, "+
				"запрос должен быть отклонен по схеме OpenAPI",
			response.Code,
		)
	}

	body = `{"timestamp":"2026-12-20T12:00:00Z","cpu":70}`
	request = httptest.NewRequest(
		http.MethodPost, "/metrics/cpu", strings.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusAccepted || savedMetric.CPU != 70 {
		t.Fatalf(
			"получен статус %d и CPU %v, ожидалась запись замера",
			response.Code, savedMetric.CPU,
		)
	}
}

func newTestRouter(t *testing.T, savers MetricSavers) http.Handler {
	t.Helper()
	handler, err := NewRouter(testOpenAPIPath, savers, nil)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func recordMetric[Metric any](
	destination *Metric,
) func(context.Context, Metric) error {
	return func(_ context.Context, metric Metric) error {
		*destination = metric
		return nil
	}
}
