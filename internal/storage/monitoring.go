package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/application"
)

const (
	batchLeaseTime   = 30 * time.Second
	requestsCounter  = "requests"
	durationSum      = "duration_sum"
	durationBucket   = "duration_bucket"
	analyzedCounter  = "analyzed"
	anomaliesCounter = "anomalies"
)

var reserveBatch = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then return {} end
local points = redis.call('LRANGE', KEYS[2], 0, tonumber(ARGV[2]) - 1)
redis.call('PSETEX', KEYS[1], ARGV[3], ARGV[1] .. ':' .. #points)
table.insert(points, 1, ARGV[1])
return points
`)

func (store *RedisStore) ReserveBatch(
	ctx context.Context, limit int,
) (application.MetricsBatch, error) {
	var batch application.MetricsBatch
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return batch, err
	}
	batch.ID = hex.EncodeToString(token[:])
	records, err := store.waitForBatch(ctx, batch.ID, limit)
	if err != nil {
		return batch, err
	}
	batch.Points, err = decodePoints(records)
	if err != nil {
		return batch, err
	}
	fields, err := store.client.HGetAll(ctx, countersKey).Result()
	if err != nil {
		return batch, err
	}
	batch.Counts = decodeCounts(fields)
	return batch, nil
}

func (store *RedisStore) waitForBatch(
	ctx context.Context, id string, limit int,
) ([]string, error) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		reply, err := reserveBatch.Run(ctx, store.client,
			[]string{batchKey, pointsKey}, id, limit, batchLeaseTime.Milliseconds(),
		).StringSlice()
		if err != nil {
			return nil, err
		}
		if len(reply) != 0 {
			return reply[1:], nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func decodePoints(records []string) ([]application.DashboardPoint, error) {
	points := make([]application.DashboardPoint, 0, len(records))
	for _, record := range records {
		timestamp, payload, _ := strings.Cut(record, " ")
		var point application.DashboardPoint
		if err := json.Unmarshal([]byte(payload), &point); err != nil {
			return nil, err
		}
		milliseconds, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			return nil, err
		}
		point.TimeMillis = milliseconds
		points = append(points, point)
	}
	return points, nil
}

var confirmBatch = redis.NewScript(`
local reservation = redis.call('GET', KEYS[1])
local prefix = ARGV[1] .. ':'
if not reservation or string.sub(reservation, 1, #prefix) ~= prefix then
    return 0
end
redis.call('LTRIM', KEYS[2], string.sub(reservation, #prefix + 1), -1)
redis.call('DEL', KEYS[1])
return 1
`)

func (store *RedisStore) ConfirmBatch(
	ctx context.Context, id string,
) error {
	confirmed, err := confirmBatch.Run(ctx, store.client,
		[]string{batchKey, pointsKey}, id,
	).Bool()
	if err == nil && !confirmed {
		return errors.New("пачка больше не закреплена за запросом")
	}
	return err
}

var releaseBatch = redis.NewScript(`
local reservation = redis.call('GET', KEYS[1])
local prefix = ARGV[1] .. ':'
if reservation and string.sub(reservation, 1, #prefix) == prefix then
    return redis.call('DEL', KEYS[1])
end
return 0
`)

func (store *RedisStore) ReleaseBatch(ctx context.Context, id string) error {
	return releaseBatch.Run(ctx, store.client, []string{batchKey}, id).Err()
}

func (store *RedisStore) RecordResponse(
	ctx context.Context, observation application.HTTPObservation,
) error {
	route := observation.Route
	seconds := observation.Duration.Seconds()
	_, err := store.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		code := strconv.Itoa(observation.Status)
		tx.HIncrBy(ctx, countersKey,
			requestsCounter+":"+route+":"+code, 1,
		)
		tx.HIncrByFloat(ctx, countersKey, durationSum+":"+route,
			seconds,
		)
		for index, bound := range application.HTTPDurationBounds() {
			if seconds <= bound {
				label := strconv.Itoa(index)
				field := durationBucket + ":" + route + ":" + label
				tx.HIncrBy(ctx, countersKey, field, 1)
			}
		}
		return nil
	})
	return err
}

func decodeCounts(fields map[string]string) application.MetricsCounts {
	counts := application.MetricsCounts{
		Measurements: make(map[string]application.MeasurementCounts),
		HTTP:         make(map[string]application.HTTPCounts),
	}
	for key, value := range fields {
		family, tail, _ := strings.Cut(key, ":")
		name, label, _ := strings.Cut(tail, ":")
		switch family {
		case analyzedCounter, anomaliesCounter:
			metric := counts.Measurements[name]
			count, _ := strconv.ParseUint(value, 10, 64)
			if family == analyzedCounter {
				metric.Analyzed = count
			} else {
				metric.Anomalies = count
			}
			counts.Measurements[name] = metric
		case requestsCounter, durationSum, durationBucket:
			metric := counts.HTTP[name]
			decodeHTTPCount(&metric, family, label, value)
			counts.HTTP[name] = metric
		}
	}
	return counts
}

func decodeHTTPCount(
	metric *application.HTTPCounts, family, label, value string,
) {
	switch family {
	case requestsCounter:
		if metric.Responses == nil {
			metric.Responses = make(map[int]uint64)
		}
		code, _ := strconv.Atoi(label)
		metric.Responses[code], _ = strconv.ParseUint(value, 10, 64)
	case durationSum:
		metric.SumSeconds, _ = strconv.ParseFloat(value, 64)
	case durationBucket:
		index, err := strconv.Atoi(label)
		if err == nil && index >= 0 && index < len(metric.Buckets) {
			metric.Buckets[index], _ = strconv.ParseUint(value, 10, 64)
		}
	}
}
