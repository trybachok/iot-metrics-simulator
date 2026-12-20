package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"iot-metrics-simulator/internal/domain"
	"iot-metrics-simulator/internal/storage"
	"iot-metrics-simulator/internal/transport"
)

func main() {
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}

	var cpuWindow storage.Window[domain.CPUMetric]
	var rpsWindow storage.Window[domain.RPSMetric]
	var latencyWindow storage.Window[domain.LatencyMetric]
	var memoryWindow storage.Window[domain.MemoryMetric]

	router, err := transport.NewRouter("openapi.yaml", transport.MetricSavers{
		CPU:     cpuWindow.Save,
		RPS:     rpsWindow.Save,
		Latency: latencyWindow.Save,
		Memory:  memoryWindow.Save,
	})
	if err != nil {
		log.Fatalf("Не удалось загрузить контракт API: %v", err)
	}

	server := &http.Server{
		Addr:              address,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}

	log.Printf("Запуск HTTP-сервера на %s", address)
	serverError := server.ListenAndServe()
	if serverError != nil {
		log.Fatalf("HTTP-сервер завершился с ошибкой: %v", serverError)
	}
}
