package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"

	"iot-metrics-simulator/internal/application"
	"iot-metrics-simulator/internal/domain"
)

const (
	keyPrefix   = "iot:pipeline:"
	resultsKey  = keyPrefix + "results"
	pointsKey   = keyPrefix + "points"
	clockKey    = keyPrefix + "clock"
	countersKey = keyPrefix + "counters"
	batchKey    = keyPrefix + "batch"
)

type RedisStore struct {
	client *redis.Client
}

func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{client: client}
}

var saveMeasurement = redis.NewScript(`
if redis.call('SETNX', KEYS[4], '1') == 1 then
    local history = redis.call('XRANGE', KEYS[3], '-', '+')
    local values = {}
    for _, entry in ipairs(history) do
        local fields = entry[2]
        for index = 1, #fields, 2 do
            if fields[index] == 'value' then
                local number = tonumber(fields[index + 1])
                if number and number >= 0 and number < math.huge then
                    table.insert(values, fields[index + 1])
                end
            end
        end
    end
    if #values == #history and #values > 0 then
        redis.call('RPUSH', KEYS[2], unpack(values))
        redis.call('LTRIM', KEYS[2], -tonumber(ARGV[2]), -1)
    end
end
return redis.call('XADD', KEYS[1], '*', 'data', ARGV[1])
`)

func (store *RedisStore) SaveMeasurement(
	ctx context.Context, measurement application.Measurement,
) (string, error) {
	payload, err := json.Marshal(measurement)
	if err != nil {
		return "", err
	}
	kind := measurement.Type
	return saveMeasurement.Run(ctx, store.client, []string{
		keyPrefix + "input:" + kind, keyPrefix + "window:" + kind,
		"iot:metrics:" + kind, keyPrefix + "initialized:" + kind,
	}, payload, domain.AnalysisWindowSize).Text()
}

func (store *RedisStore) NextForAnalysis(
	ctx context.Context, kind string,
) (application.AnalysisJob, bool, error) {
	var job application.AnalysisJob
	var entries *redis.XMessageSliceCmd
	var window *redis.StringSliceCmd
	_, err := store.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		entries = tx.XRangeN(ctx, keyPrefix+"input:"+kind, "-", "+", 1)
		window = tx.LRange(ctx, keyPrefix+"window:"+kind, 0, -1)
		return nil
	})
	if err != nil || len(entries.Val()) == 0 {
		return job, false, err
	}
	entry := entries.Val()[0]
	if err := decodeEntry(entry, &job.Measurement); err != nil {
		return job, false, err
	}
	job.Measurement.ID = entry.ID
	for _, value := range window.Val() {
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return job, false, err
		}
		job.Previous = append(job.Previous, number)
	}
	return job, true, nil
}

var completeAnalysis = redis.NewScript(`
local head = redis.call('XRANGE', KEYS[1], '-', '+', 'COUNT', 1)
if #head == 0 or head[1][1] ~= ARGV[1] then return 0 end
redis.call('XADD', KEYS[3], '*', 'data', ARGV[2])
redis.call('RPUSH', KEYS[2], ARGV[3])
redis.call('LTRIM', KEYS[2], -tonumber(ARGV[4]), -1)
redis.call('HINCRBY', KEYS[4], ARGV[5], ARGV[6])
redis.call('HINCRBY', KEYS[4], ARGV[7], ARGV[8])
redis.call('XDEL', KEYS[1], ARGV[1])
return 1
`)

func (store *RedisStore) CompleteAnalysis(
	ctx context.Context, result application.AnalysisResult,
) (bool, error) {
	payload, err := json.Marshal(result)
	if err != nil {
		return false, err
	}
	kind := result.Measurement.Type
	analyzed, anomalies := 0, 0
	if result.Analysis != nil {
		analyzed = 1
		if result.Analysis.Anomaly {
			anomalies = 1
		}
	}
	keys := []string{
		keyPrefix + "input:" + kind, keyPrefix + "window:" + kind,
		resultsKey, countersKey,
	}
	return completeAnalysis.Run(ctx, store.client, keys,
		result.Measurement.ID, payload, result.Measurement.Value,
		domain.AnalysisWindowSize, analyzedCounter+":"+kind,
		analyzed, anomaliesCounter+":"+kind, anomalies,
	).Bool()
}

func (store *RedisStore) NextForPreparation(
	ctx context.Context,
) (string, application.AnalysisResult, bool, error) {
	var result application.AnalysisResult
	entries, err := store.client.XRangeN(ctx, resultsKey, "-", "+", 1).Result()
	if err != nil || len(entries) == 0 {
		return "", result, false, err
	}
	entry := entries[0]
	if err := decodeEntry(entry, &result); err != nil {
		return "", result, false, err
	}
	return entry.ID, result, true, nil
}

var saveDashboardPoint = redis.NewScript(`
local head = redis.call('XRANGE', KEYS[1], '-', '+', 'COUNT', 1)
if #head == 0 or head[1][1] ~= ARGV[1] then return 0 end
local timestamp = tonumber(ARGV[3])
local previous = redis.call('HGET', KEYS[3], ARGV[4])
if previous and timestamp <= tonumber(previous) then
    timestamp = tonumber(previous) + 1
end
local milliseconds = string.format('%.0f', timestamp)
redis.call('RPUSH', KEYS[2], milliseconds .. ' ' .. ARGV[2])
redis.call('HSET', KEYS[3], ARGV[4], milliseconds)
redis.call('XDEL', KEYS[1], ARGV[1])
return 1
`)

func (store *RedisStore) SaveDashboardPoint(
	ctx context.Context, id string, point application.DashboardPoint,
) (bool, error) {
	payload, err := json.Marshal(point)
	if err != nil {
		return false, err
	}
	return saveDashboardPoint.Run(ctx, store.client,
		[]string{resultsKey, pointsKey, clockKey}, id, payload,
		point.TimeMillis, point.Measurement.Type,
	).Bool()
}

func decodeEntry(entry redis.XMessage, destination any) error {
	payload, exists := entry.Values["data"].(string)
	if !exists {
		return fmt.Errorf("у записи %s отсутствует поле data", entry.ID)
	}
	return json.Unmarshal([]byte(payload), destination)
}
