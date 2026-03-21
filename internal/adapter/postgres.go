package adapter

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math/rand"
	"sync/atomic"

	_ "github.com/lib/pq" // register "postgres" driver
)

const (
	pgTable      = "gobench_kv"
	pgBatchSize  = 500
	pgDriverName = "postgres"
)

// PostgresAdapter implements DBAdapter for PostgreSQL using database/sql + lib/pq.
// It maintains a connection pool sized to the configured concurrency level and
// operates against a simple key-value table (gobench_kv) to minimise schema
// complexity while exercising realistic read/write paths.
type PostgresAdapter struct {
	db          *sql.DB
	cfg         AdapterConfig
	recordCount atomic.Int64 // populated by Seed; used for random-key reads
	payload     []byte       // reusable random payload for writes
}

func init() {
	Register("postgres", func() DBAdapter { return &PostgresAdapter{} })
}

// Init opens the connection pool, verifies connectivity with a Ping, and
// configures pool bounds based on AdapterConfig.Concurrency.
func (p *PostgresAdapter) Init(ctx context.Context, cfg AdapterConfig) error {
	p.cfg = cfg

	db, err := sql.Open(pgDriverName, cfg.ConnectionString)
	if err != nil {
		return fmt.Errorf("postgres: open: %w", err)
	}

	// Size the pool to match worker concurrency so every goroutine can hold
	// an active connection without contention.
	db.SetMaxOpenConns(cfg.Concurrency)
	db.SetMaxIdleConns(cfg.Concurrency)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("postgres: ping: %w", err)
	}

	p.db = db

	// Pre-generate a reusable seed payload. Random bytes are hex-encoded so the
	// resulting string is always valid UTF-8 (Postgres TEXT requires valid UTF-8).
	size := cfg.PayloadSizeBytes
	if size <= 0 {
		size = 16
	}
	raw := make([]byte, size)
	rand.Read(raw) //nolint:gosec // benchmark data, not a secret
	p.payload = []byte(hex.EncodeToString(raw))

	return nil
}

// Seed creates (or recreates) the gobench_kv table and inserts recordCount rows
// in batches of pgBatchSize. The operation is idempotent: it drops and recreates
// the table on every call so repeated runs start from a clean state.
func (p *PostgresAdapter) Seed(ctx context.Context, recordCount int) error {
	ddl := fmt.Sprintf(`
DROP TABLE IF EXISTS %s;
CREATE TABLE %s (
    id      BIGINT PRIMARY KEY,
    payload TEXT NOT NULL
);`, pgTable, pgTable)

	if _, err := p.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("postgres: seed DDL: %w", err)
	}

	for start := 0; start < recordCount; start += pgBatchSize {
		end := start + pgBatchSize
		if end > recordCount {
			end = recordCount
		}
		if err := p.insertBatch(ctx, start, end); err != nil {
			return err
		}
	}

	p.recordCount.Store(int64(recordCount))
	return nil
}

// insertBatch inserts rows [start, end) into gobench_kv in a single transaction.
func (p *PostgresAdapter) insertBatch(ctx context.Context, start, end int) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("postgres: begin batch tx: %w", err)
	}

	stmt, err := tx.PrepareContext(ctx, fmt.Sprintf("INSERT INTO %s (id, payload) VALUES ($1, $2)", pgTable))
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("postgres: prepare insert: %w", err)
	}
	defer stmt.Close()

	// p.payload is already hex-encoded and therefore valid UTF-8.
	payloadStr := string(p.payload)
	for i := start; i < end; i++ {
		if _, err := stmt.ExecContext(ctx, i, payloadStr); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("postgres: insert row %d: %w", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("postgres: commit batch: %w", err)
	}
	return nil
}

// DoRead executes a single SELECT by a random primary key drawn uniformly from
// [0, recordCount). The row is scanned into a local variable and discarded;
// the goal is to exercise the DB read path and measure latency.
func (p *PostgresAdapter) DoRead(ctx context.Context) error {
	n := p.recordCount.Load()
	if n == 0 {
		return fmt.Errorf("postgres: DoRead called before Seed")
	}
	id := rand.Int63n(n) //nolint:gosec

	var payload string
	row := p.db.QueryRowContext(ctx,
		fmt.Sprintf("SELECT payload FROM %s WHERE id = $1", pgTable), id)
	if err := row.Scan(&payload); err != nil {
		return fmt.Errorf("postgres: read id=%d: %w", id, err)
	}
	return nil
}

// DoWrite performs an UPSERT (INSERT … ON CONFLICT DO UPDATE) with a fresh
// random payload of the configured size. Using UPSERT keeps the table size
// bounded while still exercising both the write and index-update paths.
func (p *PostgresAdapter) DoWrite(ctx context.Context) error {
	n := p.recordCount.Load()
	if n == 0 {
		return fmt.Errorf("postgres: DoWrite called before Seed")
	}
	id := rand.Int63n(n) //nolint:gosec

	// Generate a fresh random payload per write and hex-encode it so the string
	// is always valid UTF-8 regardless of the random byte values.
	raw := make([]byte, len(p.payload)/2) // half the hex length = original byte count
	if len(raw) == 0 {
		raw = make([]byte, 8)
	}
	rand.Read(raw) //nolint:gosec
	payload := hex.EncodeToString(raw)

	_, err := p.db.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO %s (id, payload) VALUES ($1, $2)
		             ON CONFLICT (id) DO UPDATE SET payload = EXCLUDED.payload`, pgTable),
		id, payload)
	if err != nil {
		return fmt.Errorf("postgres: write id=%d: %w", id, err)
	}
	return nil
}

// Close drains and closes the underlying connection pool.
func (p *PostgresAdapter) Close() error {
	if p.db == nil {
		return nil
	}
	if err := p.db.Close(); err != nil {
		return fmt.Errorf("postgres: close: %w", err)
	}
	return nil
}
