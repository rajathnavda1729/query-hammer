package adapter_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/rajathnavadapr/query-hammer/internal/adapter"
)

// clickhouseDSN returns the ClickHouse DSN used for integration tests.
// Set CLICKHOUSE_DSN (e.g. "clickhouse://gobench:gobench@localhost:9000/gobench")
// to enable; tests are skipped automatically when the variable is absent.
func clickhouseDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("CLICKHOUSE_DSN not set – skipping ClickHouse integration tests")
	}
	return dsn
}

func newClickHouseAdapter(t *testing.T) adapter.DBAdapter {
	t.Helper()
	a, err := adapter.NewAdapter("clickhouse")
	if err != nil {
		t.Fatalf("NewAdapter(clickhouse): %v", err)
	}
	return a
}

// TestClickHouseAdapter_InitPing verifies Init and connectivity.
func TestClickHouseAdapter_InitPing(t *testing.T) {
	dsn := clickhouseDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	a := newClickHouseAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
}

// TestClickHouseAdapter_SeedRowCount seeds N rows and verifies the table
// contains exactly that many rows.
func TestClickHouseAdapter_SeedRowCount(t *testing.T) {
	dsn := clickhouseDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := newClickHouseAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	const want = 1000
	if err := a.Seed(ctx, want); err != nil {
		t.Fatalf("Seed: %v", err)
	}

	conn := mustClickHouseConn(t, dsn)
	defer conn.Close()

	row := conn.QueryRow(ctx, "SELECT COUNT(*) FROM gobench_kv")
	var got uint64
	if err := row.Scan(&got); err != nil {
		t.Fatalf("COUNT: %v", err)
	}
	if got != want {
		t.Errorf("row count: got %d, want %d", got, want)
	}
}

// TestClickHouseAdapter_SeedIsIdempotent verifies that Seed called twice
// leaves exactly recordCount rows (DROP + recreate, not additive).
func TestClickHouseAdapter_SeedIsIdempotent(t *testing.T) {
	dsn := clickhouseDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	a := newClickHouseAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	const want = 500
	for i := 0; i < 2; i++ {
		if err := a.Seed(ctx, want); err != nil {
			t.Fatalf("Seed call %d: %v", i+1, err)
		}
	}

	conn := mustClickHouseConn(t, dsn)
	defer conn.Close()

	row := conn.QueryRow(ctx, "SELECT COUNT(*) FROM gobench_kv")
	var got uint64
	if err := row.Scan(&got); err != nil {
		t.Fatalf("COUNT: %v", err)
	}
	if got != want {
		t.Errorf("row count after double-seed: got %d, want %d", got, want)
	}
}

// TestClickHouseAdapter_DoRead verifies DoRead succeeds after seeding.
func TestClickHouseAdapter_DoRead(t *testing.T) {
	dsn := clickhouseDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := newClickHouseAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := a.Seed(ctx, 500); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	for i := 0; i < 10; i++ {
		if err := a.DoRead(ctx); err != nil {
			t.Fatalf("DoRead iteration %d: %v", i, err)
		}
	}
}

// TestClickHouseAdapter_DoWrite verifies DoWrite succeeds after seeding.
func TestClickHouseAdapter_DoWrite(t *testing.T) {
	dsn := clickhouseDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := newClickHouseAdapter(t)
	defer a.Close()

	if err := a.Init(ctx, adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := a.Seed(ctx, 500); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	for i := 0; i < 10; i++ {
		if err := a.DoWrite(ctx); err != nil {
			t.Fatalf("DoWrite iteration %d: %v", i, err)
		}
	}
}

// mustClickHouseConn opens a direct ClickHouse connection for test assertions.
func mustClickHouseConn(t *testing.T, dsn string) clickhouse.Conn {
	t.Helper()
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse ClickHouse DSN for verification: %v", err)
	}
	conn, err := clickhouse.Open(opts)
	if err != nil {
		t.Fatalf("open ClickHouse verification conn: %v", err)
	}
	return conn
}
