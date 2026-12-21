package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/application"
	"iot-metrics-simulator/internal/storage"
)

func TestPrometheusBatchAndMillisecondCollision(t *testing.T) {
	prometheusURL := os.Getenv("IOT_TEST_PROMETHEUS_URL")
	redisAddress := os.Getenv("IOT_TEST_REDIS_ADDR")
	listenAddress := os.Getenv("IOT_TEST_EXPORT_ADDR")
	if prometheusURL == "" || redisAddress == "" || listenAddress == "" {
		t.Skip("требуются тестовые Prometheus, Redis и адрес экспортера")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	database := 0
	if configured := os.Getenv("IOT_TEST_REDIS_DB"); configured != "" {
		var err error
		database, err = strconv.Atoi(configured)
		if err != nil || database < 0 {
			t.Fatalf("некорректный номер тестовой базы Redis: %q", configured)
		}
	}
	client := redis.NewClient(&redis.Options{Addr: redisAddress, DB: database})
	t.Cleanup(func() { _ = client.Close() })
	if count, err := client.DBSize(ctx).Result(); err != nil || count != 0 {
		t.Fatalf("требуется пустая база Redis: ключей %d, ошибка %v", count, err)
	}
	store := storage.NewRedisStore(client)
	service := application.NewMetricService(store, store, store)
	workerCtx, stopWorkers := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { service.RunAnalytics(workerCtx) })
	workers.Go(func() { service.RunDashboardPreparation(workerCtx) })
	t.Cleanup(func() { stopWorkers(); workers.Wait() })

	router, err := NewRouter(
		testOpenAPIPath, MetricSavers{CPU: service.SaveCPU}, store,
	)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Truncate(time.Millisecond).Add(-time.Second)
	for index := range 50 {
		postCPU(t, router, stamp.Add(time.Duration(index-50)*time.Millisecond),
			10+index%2*10,
		)
	}
	postCPU(t, router, stamp.Add(100*time.Microsecond), 30)
	postCPU(t, router, stamp.Add(900*time.Microsecond), 20)
	points := awaitDashboardPoints(t, ctx, store, 52)
	for _, point := range points[50:] {
		if point.Measurement.Timestamp.UnixMilli() != stamp.UnixMilli() {
			t.Fatalf("исходное время изменилось: %s", point.Measurement.Timestamp)
		}
	}

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", NewMetricsHandler(store))
	mux.HandleFunc("GET /collision", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", openMetricsType)
		timestamp := openMetricsTime(stamp.UnixMilli())
		fmt.Fprintf(w, "# TYPE iot_test_collision gauge\n"+
			"iot_test_collision 30 %s\niot_test_collision 20 %s\n# EOF\n",
			timestamp, timestamp,
		)
	})
	listener, err := net.Listen("tcp", listenAddress)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	assertSamples(t, ctx, prometheusURL,
		`iot_cpu_percent{series="value"}[2m]`, stamp.UnixMilli()-50, 52,
		[]prometheusSample{{stamp.UnixMilli(), "30"}, {stamp.UnixMilli() + 1, "20"}},
	)
	assertSamples(t, ctx, prometheusURL,
		`iot_cpu_percent{series="rolling_average"}[2m]`, stamp.UnixMilli(), 2,
		[]prometheusSample{
			{stamp.UnixMilli(), "15"}, {stamp.UnixMilli() + 1, "15.4"},
		},
	)
	assertSamples(t, ctx, prometheusURL,
		"iot_test_collision[2m]", stamp.UnixMilli(), 1,
		[]prometheusSample{{stamp.UnixMilli(), "30"}},
	)
	for _, check := range []struct{ query, want string }{
		{`iot_http_requests_total{route="/metrics/cpu",code="202"}[2m]`, "52"},
		{`iot_http_request_duration_seconds_count{route="/metrics/cpu"}[2m]`, "52"},
		{`iot_analyzed_measurements_total{metric="cpu"}[2m]`, "2"},
		{`iot_anomalies_total{metric="cpu"}[2m]`, "1"},
	} {
		samples, err := readSamples(ctx, prometheusURL, check.query)
		if err != nil || len(samples) == 0 ||
			samples[len(samples)-1].value != check.want {
			t.Errorf("%s: точки %v, ошибка %v", check.query, samples, err)
		}
	}

}

func postCPU(
	t *testing.T, handler http.Handler, timestamp time.Time, value int,
) {
	t.Helper()
	body := fmt.Sprintf(`{"timestamp":%q,"cpu":%d}`,
		timestamp.UTC().Format(time.RFC3339Nano), value,
	)
	request := httptest.NewRequest(
		http.MethodPost, cpuPath, strings.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("POST: %d %s", response.Code, response.Body.String())
	}
}

func awaitDashboardPoints(
	t *testing.T, ctx context.Context, store *storage.RedisStore, count int,
) []application.DashboardPoint {
	t.Helper()
	for ctx.Err() == nil {
		batch, err := store.ReserveBatch(ctx, count+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.ReleaseBatch(ctx, batch.ID); err != nil {
			t.Fatal(err)
		}
		if len(batch.Points) == count {
			return batch.Points
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("подготовлены не все %d точек", count)
	return nil
}

type prometheusSample struct {
	milliseconds int64
	value        string
}

func assertSamples(
	t *testing.T, ctx context.Context, endpoint, query string,
	firstTimestamp int64, count int, tail []prometheusSample,
) {
	t.Helper()
	var samples []prometheusSample
	var err error
	for ctx.Err() == nil {
		samples, err = readSamples(ctx, endpoint, query)
		samples = slices.DeleteFunc(samples, func(sample prometheusSample) bool {
			return sample.milliseconds < firstTimestamp
		})
		if err == nil && len(samples) >= count {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil || len(samples) != count ||
		!slices.Equal(samples[len(samples)-len(tail):], tail) {
		t.Fatalf("%s: точки %v, ошибка %v", query, samples, err)
	}
	t.Logf("%s: %d точек, последние %v", query, len(samples), tail)
}

func readSamples(
	ctx context.Context, endpoint, query string,
) ([]prometheusSample, error) {
	address := endpoint + "/api/v1/query?query=" + url.QueryEscape(query)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		return nil, fmt.Errorf("Prometheus: %d %s", response.StatusCode, body)
	}
	var payload struct {
		Data struct {
			Result []struct{ Values [][2]json.RawMessage } `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Data.Result) == 0 {
		return nil, nil
	}
	if len(payload.Data.Result) != 1 {
		return nil, fmt.Errorf("получено рядов: %d", len(payload.Data.Result))
	}
	var samples []prometheusSample
	for _, pair := range payload.Data.Result[0].Values {
		var timestamp float64
		var value string
		if err := json.Unmarshal(pair[0], &timestamp); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(pair[1], &value); err != nil {
			return nil, err
		}
		milliseconds := int64(math.Round(timestamp * 1000))
		samples = append(samples, prometheusSample{milliseconds, value})
	}
	return samples, nil
}
