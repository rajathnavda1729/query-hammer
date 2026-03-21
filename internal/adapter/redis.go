package adapter

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"math/rand"
	"sync/atomic"

	goredis "github.com/redis/go-redis/v9"
)

const redisKeyPrefix = "gobench:"

// RedisAdapter implements DBAdapter for Redis using go-redis/v9.
// Keys follow the pattern "gobench:<id>" and values are hex-encoded random
// payloads, keeping all stored strings valid UTF-8.
type RedisAdapter struct {
	client      *goredis.Client
	cfg         AdapterConfig
	recordCount atomic.Int64
	payload     string // hex-encoded seed payload, reused across Seed calls
}

func init() {
	Register("redis", func() DBAdapter { return &RedisAdapter{} })
}

// Init parses the connection string as a Redis URL, creates the client, and
// verifies connectivity with a PING command.
//
// Connection string format: redis://[:password@]host[:port][/db]
// Example: redis://localhost:6379/0
func (r *RedisAdapter) Init(ctx context.Context, cfg AdapterConfig) error {
	r.cfg = cfg

	opts, err := goredis.ParseURL(cfg.ConnectionString)
	if err != nil {
		return fmt.Errorf("redis: parse URL %q: %w", cfg.ConnectionString, err)
	}
	opts.PoolSize = cfg.Concurrency
	opts.MinIdleConns = cfg.Concurrency / 2

	r.client = goredis.NewClient(opts)

	if err := r.client.Ping(ctx).Err(); err != nil {
		_ = r.client.Close()
		return fmt.Errorf("redis: ping: %w", err)
	}

	size := cfg.PayloadSizeBytes
	if size <= 0 {
		size = 16
	}
	raw := make([]byte, size)
	_, _ = crand.Read(raw)
	r.payload = hex.EncodeToString(raw)

	return nil
}

// Seed flushes the current database and populates it with recordCount keys
// using a pipeline for throughput. The flush makes Seed idempotent.
func (r *RedisAdapter) Seed(ctx context.Context, recordCount int) error {
	if err := r.client.FlushDB(ctx).Err(); err != nil {
		return fmt.Errorf("redis: flushdb: %w", err)
	}

	const batchSize = 1000
	for start := 0; start < recordCount; start += batchSize {
		end := start + batchSize
		if end > recordCount {
			end = recordCount
		}
		pipe := r.client.Pipeline()
		for i := start; i < end; i++ {
			pipe.Set(ctx, fmt.Sprintf("%s%d", redisKeyPrefix, i), r.payload, 0)
		}
		if _, err := pipe.Exec(ctx); err != nil {
			return fmt.Errorf("redis: seed pipeline [%d,%d): %w", start, end, err)
		}
	}

	r.recordCount.Store(int64(recordCount))
	return nil
}

// DoRead performs a GET on a randomly chosen key from the seeded range.
func (r *RedisAdapter) DoRead(ctx context.Context) error {
	n := r.recordCount.Load()
	if n == 0 {
		return fmt.Errorf("redis: DoRead called before Seed")
	}
	key := fmt.Sprintf("%s%d", redisKeyPrefix, rand.Int63n(n)) //nolint:gosec

	if err := r.client.Get(ctx, key).Err(); err != nil {
		return fmt.Errorf("redis: GET %s: %w", key, err)
	}
	return nil
}

// DoWrite performs a SET on a randomly chosen key with a fresh hex payload.
func (r *RedisAdapter) DoWrite(ctx context.Context) error {
	n := r.recordCount.Load()
	if n == 0 {
		return fmt.Errorf("redis: DoWrite called before Seed")
	}
	key := fmt.Sprintf("%s%d", redisKeyPrefix, rand.Int63n(n)) //nolint:gosec

	raw := make([]byte, len(r.payload)/2)
	if len(raw) == 0 {
		raw = make([]byte, 8)
	}
	_, _ = crand.Read(raw)
	value := hex.EncodeToString(raw)

	if err := r.client.Set(ctx, key, value, 0).Err(); err != nil {
		return fmt.Errorf("redis: SET %s: %w", key, err)
	}
	return nil
}

// Close shuts down the Redis client connection pool.
func (r *RedisAdapter) Close() error {
	if r.client == nil {
		return nil
	}
	if err := r.client.Close(); err != nil {
		return fmt.Errorf("redis: close: %w", err)
	}
	return nil
}
