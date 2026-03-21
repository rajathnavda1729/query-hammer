package adapter_test

import (
	"context"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/rajathnavadapr/query-hammer/internal/adapter"
)

// redisDSN returns the Redis URL used for integration tests.
// Set REDIS_DSN (e.g. "redis://localhost:6379/1") to enable; tests are
// skipped automatically when the variable is absent.
func redisDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("REDIS_DSN")
	if dsn == "" {
		t.Skip("REDIS_DSN not set – skipping Redis integration tests")
	}
	return dsn
}

func newRedisAdapter(t *testing.T) adapter.DBAdapter {
	t.Helper()
	a, err := adapter.NewAdapter("redis")
	if err != nil {
		t.Fatalf("NewAdapter(redis): %v", err)
	}
	return a
}

// verificationRedisClient opens a direct go-redis client for assertions.
func verificationRedisClient(t *testing.T, dsn string) *goredis.Client {
	t.Helper()
	opts, err := goredis.ParseURL(dsn)
	if err != nil {
		t.Fatalf("parse Redis URL for verification: %v", err)
	}
	return goredis.NewClient(opts)
}

// TestRedisAdapter_InitPing verifies that Init succeeds and the connection
// pool can reach the Redis server.
func TestRedisAdapter_InitPing(t *testing.T) {
	dsn := redisDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	a := newRedisAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
}

// TestRedisAdapter_SeedKeyCount seeds N keys and verifies the database
// contains exactly that many keys afterwards.
func TestRedisAdapter_SeedKeyCount(t *testing.T) {
	dsn := redisDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := newRedisAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	const want = 500
	if err := a.Seed(ctx, want); err != nil {
		t.Fatalf("Seed: %v", err)
	}

	rc := verificationRedisClient(t, dsn)
	defer rc.Close()

	got, err := rc.DBSize(ctx).Result()
	if err != nil {
		t.Fatalf("DBSIZE: %v", err)
	}
	if got != int64(want) {
		t.Errorf("key count: got %d, want %d", got, want)
	}
}

// TestRedisAdapter_SeedIsIdempotent verifies that calling Seed twice leaves
// exactly recordCount keys (FlushDB + re-seed, not additive).
func TestRedisAdapter_SeedIsIdempotent(t *testing.T) {
	dsn := redisDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := newRedisAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	const want = 300
	for i := 0; i < 2; i++ {
		if err := a.Seed(ctx, want); err != nil {
			t.Fatalf("Seed call %d: %v", i+1, err)
		}
	}

	rc := verificationRedisClient(t, dsn)
	defer rc.Close()

	got, err := rc.DBSize(ctx).Result()
	if err != nil {
		t.Fatalf("DBSIZE: %v", err)
	}
	if got != int64(want) {
		t.Errorf("key count after double-seed: got %d, want %d", got, want)
	}
}

// TestRedisAdapter_DoRead verifies DoRead succeeds after seeding.
func TestRedisAdapter_DoRead(t *testing.T) {
	dsn := redisDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := newRedisAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := a.Seed(ctx, 200); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	for i := 0; i < 10; i++ {
		if err := a.DoRead(ctx); err != nil {
			t.Fatalf("DoRead iteration %d: %v", i, err)
		}
	}
}

// TestRedisAdapter_DoWrite verifies DoWrite succeeds after seeding.
func TestRedisAdapter_DoWrite(t *testing.T) {
	dsn := redisDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := newRedisAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := a.Seed(ctx, 200); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	for i := 0; i < 10; i++ {
		if err := a.DoWrite(ctx); err != nil {
			t.Fatalf("DoWrite iteration %d: %v", i, err)
		}
	}
}
