package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/storage"
	"iot-metrics-simulator/internal/transport"
)

func main() {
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
		// Повтор XADD после потери ответа может добавить тот же замер дважды
		MaxRetries: -1,
	})
	defer redisClient.Close()
	metricStore := storage.NewRedisStore(redisClient)

	router, err := transport.NewRouter("openapi.yaml", transport.MetricSavers{
		CPU:     metricStore.SaveCPU,
		RPS:     metricStore.SaveRPS,
		Latency: metricStore.SaveLatency,
		Memory:  metricStore.SaveMemory,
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
