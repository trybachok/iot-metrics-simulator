package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"iot-metrics-simulator/internal/application"
)

func TestMetricsBatchConfirmation(t *testing.T) {
	for _, test := range []struct {
		name   string
		broken bool
		want   string
	}{
		{name: "записанный ответ", want: "confirm"},
		{name: "ошибка записи", broken: true, want: "release"},
		{name: "ошибка отправки ответа", want: "release"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &batchRecorder{}
			response := httptest.NewRecorder()
			var writer http.ResponseWriter = response
			if test.broken {
				writer = brokenMetricsWriter{ResponseWriter: response}
			} else if test.want == "release" {
				writer = struct{ http.ResponseWriter }{response}
			}
			request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
			NewMetricsHandler(store).ServeHTTP(writer, request)
			want := []string{"reserve", test.want + ":batch-id"}
			if !slices.Equal(store.operations, want) {
				t.Fatalf("операции %v, ожидались %v", store.operations, want)
			}
		})
	}
}

func TestMetricsHeadDoesNotReserveBatch(t *testing.T) {
	store := &batchRecorder{}
	request := httptest.NewRequest(http.MethodHead, "/metrics", nil)
	response := httptest.NewRecorder()
	NewMetricsHandler(store).ServeHTTP(response, request)
	if response.Code != http.StatusMethodNotAllowed || len(store.operations) != 0 {
		t.Fatalf("HEAD: код %d, операции %v", response.Code, store.operations)
	}
}

type brokenMetricsWriter struct{ http.ResponseWriter }

func (brokenMetricsWriter) Write([]byte) (int, error) {
	return 0, errors.New("ошибка записи")
}

type batchRecorder struct{ operations []string }

func (store *batchRecorder) ReserveBatch(
	context.Context, int,
) (application.MetricsBatch, error) {
	store.operations = append(store.operations, "reserve")
	return application.MetricsBatch{ID: "batch-id"}, nil
}

func (store *batchRecorder) ConfirmBatch(_ context.Context, id string) error {
	store.operations = append(store.operations, "confirm:"+id)
	return nil
}

func (store *batchRecorder) ReleaseBatch(_ context.Context, id string) error {
	store.operations = append(store.operations, "release:"+id)
	return nil
}
