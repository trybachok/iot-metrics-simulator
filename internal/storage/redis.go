package storage

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/domain"
)

type RedisStore struct {
	client *redis.Client
}

func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{client: client}
}

func (store *RedisStore) Append(requestContext context.Context, metricName string, timestamp time.Time, value float64) ([]float64, error) {
	stream := "iot:metrics:" + metricName
	var history *redis.XMessageSliceCmd

	// Транзакция читает окно до записи нового замера, даже когда пишут две реплики
	_, transactionError := store.client.TxPipelined(requestContext, func(transaction redis.Pipeliner) error {
		history = transaction.XRange(requestContext, stream, "-", "+")
		transaction.XAdd(requestContext, &redis.XAddArgs{
			Stream: stream,
			MaxLen: domain.AnalysisWindowSize,
			Approx: false,
			Values: map[string]any{
				"timestamp": timestamp.UTC().Format(time.RFC3339Nano),
				"value":     value,
			},
		})
		return nil
	})
	if transactionError != nil {
		return nil, transactionError
	}

	entries := history.Val()
	if len(entries) != domain.AnalysisWindowSize {
		return nil, nil
	}

	previousValues := make([]float64, 0, len(entries))
	for _, entry := range entries {
		storedValue, hasValue := entry.Values["value"].(string)
		number, parseError := strconv.ParseFloat(storedValue, 64)
		if !hasValue || parseError != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
			// Запись уже принята, но поврежденное окно нельзя использовать для расчета
			slog.WarnContext(requestContext, "Некорректный замер в истории Redis", "stream", stream, "id", entry.ID)
			return nil, nil
		}
		previousValues = append(previousValues, number)
	}
	return previousValues, nil
}
