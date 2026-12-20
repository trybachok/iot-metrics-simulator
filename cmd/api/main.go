package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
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

	return serve(server, metricService)
}

func serve(
	server *http.Server,
	metricService *application.MetricService,
) error {
	shutdownSignal, stop := signal.NotifyContext(
		context.Background(), os.Interrupt, syscall.SIGTERM,
	)
	defer stop()

	go metricService.RunAnalytics()
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("Запуск HTTP-сервера на %s", server.Addr)
		serverErrors <- server.ListenAndServe()
	}()

	var serverError error
	select {
	case serverError = <-serverErrors:
	case <-shutdownSignal.Done():
	}

	shutdownContext, cancel := context.WithTimeout(
		context.Background(), 15*time.Second,
	)
	defer cancel()
	if err := server.Shutdown(shutdownContext); err != nil {
		return fmt.Errorf("ошибка остановки HTTP-сервера: %w", err)
	}

	// После завершения HTTP-запросов закрываем канал аналитики
	metricService.StopAnalytics()
	if serverError != nil && !errors.Is(serverError, http.ErrServerClosed) {
		return fmt.Errorf(
			"HTTP-сервер завершился с ошибкой: %w", serverError,
		)
	}
	return nil
}
