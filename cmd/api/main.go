package main

import (
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/application"
	"iot-metrics-simulator/internal/storage"
	"iot-metrics-simulator/internal/transport"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if os.Getenv("LOG_LEVEL") == "debug" {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}

	redisAddress := os.Getenv("REDIS_ADDR")
	if redisAddress == "" {
		redisAddress = "127.0.0.1:6379"
	}

	redisClient := redis.NewClient(&redis.Options{
		Addr:     redisAddress,
		Password: os.Getenv("REDIS_PASSWORD"),
		// Отключает автоматический повтор команд Redis
		MaxRetries: -1,
	})
	defer func() {
		if closeError := redisClient.Close(); closeError != nil {
			log.Printf(
				"Ошибка закрытия Redis-клиента: %v", closeError,
			)
		}
	}()
	metricStore := storage.NewRedisStore(redisClient)
	metricService := application.NewMetricService(metricStore)

	savers := transport.MetricSavers{
		CPU:     metricService.SaveCPU,
		RPS:     metricService.SaveRPS,
		Latency: metricService.SaveLatency,
		Memory:  metricService.SaveMemory,
	}
	router, err := transport.NewRouter("openapi.yaml", savers)
	if err != nil {
		return fmt.Errorf("не удалось загрузить контракт API: %w", err)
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
		return fmt.Errorf(
			"HTTP-сервер завершился с ошибкой: %w", serverError,
		)
	}
	return nil
}
