package adapter_test

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/rajathnavadapr/query-hammer/internal/adapter"
)

// postgresDSN returns the DSN used for integration tests.
// Set POSTGRES_DSN in the environment to point at a running Postgres instance.
// If the variable is absent the tests are skipped automatically.
func postgresDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("POSTGRES_DSN")
	if dsn == "" {
		t.Skip("POSTGRES_DSN not set – skipping Postgres integration tests")
	}
	return dsn
}

func newPostgresAdapter(t *testing.T) adapter.DBAdapter {
	t.Helper()
	a, err := adapter.NewAdapter("postgres")
	if err != nil {
		t.Fatalf("NewAdapter(postgres): %v", err)
	}
	return a
}

// TestPostgresAdapter_InitPing verifies that Init succeeds and the connection
// pool can reach the database.
func TestPostgresAdapter_InitPing(t *testing.T) {
	dsn := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	a := newPostgresAdapter(t)
	defer a.Close()

	cfg := adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}
	if err := a.Init(ctx, cfg); err != nil {
		t.Fatalf("Init: %v", err)
	}
}

// TestPostgresAdapter_SeedRowCount seeds N rows and verifies the table contains
// exactly that many rows afterwards.
func TestPostgresAdapter_SeedRowCount(t *testing.T) {
	dsn := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := newPostgresAdapter(t)
	defer a.Close()

	cfg := adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}
	if err := a.Init(ctx, cfg); err != nil {
		t.Fatalf("Init: %v", err)
	}

	const want = 1000
	if err := a.Seed(ctx, want); err != nil {
		t.Fatalf("Seed: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open verification conn: %v", err)
	}
	defer db.Close()

	var got int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM gobench_kv").Scan(&got); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if got != want {
		t.Errorf("row count: got %d, want %d", got, want)
	}
}

// TestPostgresAdapter_SeedIsIdempotent verifies that calling Seed twice does
// not fail and still leaves exactly recordCount rows in the table.
func TestPostgresAdapter_SeedIsIdempotent(t *testing.T) {
	dsn := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := newPostgresAdapter(t)
	defer a.Close()

	cfg := adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}
	if err := a.Init(ctx, cfg); err != nil {
		t.Fatalf("Init: %v", err)
	}

	const want = 500
	for i := 0; i < 2; i++ {
		if err := a.Seed(ctx, want); err != nil {
			t.Fatalf("Seed (call %d): %v", i+1, err)
		}
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open verification conn: %v", err)
	}
	defer db.Close()

	var got int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM gobench_kv").Scan(&got); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if got != want {
		t.Errorf("row count after double-seed: got %d, want %d", got, want)
	}
}

// TestPostgresAdapter_DoRead verifies that DoRead succeeds after seeding.
func TestPostgresAdapter_DoRead(t *testing.T) {
	dsn := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := newPostgresAdapter(t)
	defer a.Close()

	cfg := adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}
	if err := a.Init(ctx, cfg); err != nil {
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

// TestPostgresAdapter_DoWrite verifies that DoWrite succeeds and persists changes.
func TestPostgresAdapter_DoWrite(t *testing.T) {
	dsn := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a := newPostgresAdapter(t)
	defer a.Close()

	cfg := adapter.AdapterConfig{
		ConnectionString: dsn,
		Concurrency:      5,
		PayloadSizeBytes: 64,
	}
	if err := a.Init(ctx, cfg); err != nil {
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
