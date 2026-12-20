package storage

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/domain"
)

const streamMaxLength = 50

type RedisStore struct {
	client *redis.Client
}

func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{client: client}
}

func (store *RedisStore) SaveCPU(requestContext context.Context, metric domain.CPUMetric) error {
	return store.save(requestContext, "iot:metrics:cpu", metric.Timestamp, metric.CPU)
}

func (store *RedisStore) SaveRPS(requestContext context.Context, metric domain.RPSMetric) error {
	return store.save(requestContext, "iot:metrics:rps", metric.Timestamp, metric.RPS)
}

func (store *RedisStore) SaveLatency(requestContext context.Context, metric domain.LatencyMetric) error {
	return store.save(requestContext, "iot:metrics:latency", metric.Timestamp, metric.LatencyMS)
}

func (store *RedisStore) SaveMemory(requestContext context.Context, metric domain.MemoryMetric) error {
	return store.save(requestContext, "iot:metrics:memory", metric.Timestamp, metric.MemoryPercent)
}

func (store *RedisStore) save(requestContext context.Context, stream string, timestamp time.Time, value float64) error {
	return store.client.XAdd(requestContext, &redis.XAddArgs{
		Stream: stream,
		MaxLen: streamMaxLength,
		Approx: false,
		Values: map[string]any{
			"timestamp": timestamp.UTC().Format(time.RFC3339Nano),
			"value":     value,
		},
	}).Err()
}
