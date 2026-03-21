package adapter

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"math/rand"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

const (
	chTable     = "gobench_kv"
	chBatchSize = 5000
)

// ClickHouseAdapter implements DBAdapter for ClickHouse using clickhouse-go/v2.
// It stores rows in a MergeTree table (gobench_kv) with an id + payload column
// layout matching the Postgres adapter so workload configs are interchangeable.
type ClickHouseAdapter struct {
	conn        driver.Conn
	cfg         AdapterConfig
	recordCount atomic.Int64
	payload     string // hex-encoded seed payload
}

func init() {
	Register("clickhouse", func() DBAdapter { return &ClickHouseAdapter{} })
}

// Init parses the ClickHouse DSN, opens a native TCP connection, and verifies
// connectivity with a Ping.
//
// Connection string format: clickhouse://[user:password@]host[:port]/database
// Example: clickhouse://gobench:gobench@localhost:9000/gobench
func (c *ClickHouseAdapter) Init(ctx context.Context, cfg AdapterConfig) error {
	c.cfg = cfg

	opts, err := clickhouse.ParseDSN(cfg.ConnectionString)
	if err != nil {
		return fmt.Errorf("clickhouse: parse DSN: %w", err)
	}
	opts.MaxOpenConns = cfg.Concurrency
	opts.MaxIdleConns = cfg.Concurrency / 2
	opts.ConnMaxLifetime = time.Hour
	opts.DialTimeout = 10 * time.Second

	conn, err := clickhouse.Open(opts)
	if err != nil {
		return fmt.Errorf("clickhouse: open: %w", err)
	}
	if err := conn.Ping(ctx); err != nil {
		_ = conn.Close()
		return fmt.Errorf("clickhouse: ping: %w", err)
	}
	c.conn = conn

	size := cfg.PayloadSizeBytes
	if size <= 0 {
		size = 16
	}
	raw := make([]byte, size)
	_, _ = crand.Read(raw)
	c.payload = hex.EncodeToString(raw)

	return nil
}

// Seed (re)creates the gobench_kv MergeTree table and bulk-inserts recordCount
// rows in batches of chBatchSize. The operation is idempotent because the table
// is dropped and recreated on every call.
//
// ClickHouse does not allow multiple statements in a single Exec call, so DROP
// and CREATE are issued as two separate round-trips.
func (c *ClickHouseAdapter) Seed(ctx context.Context, recordCount int) error {
	if err := c.conn.Exec(ctx, fmt.Sprintf("DROP TABLE IF EXISTS %s", chTable)); err != nil {
		return fmt.Errorf("clickhouse: drop table: %w", err)
	}

	createDDL := fmt.Sprintf(`CREATE TABLE %s (
    id      UInt64,
    payload String
) ENGINE = MergeTree()
  ORDER BY id`, chTable)

	if err := c.conn.Exec(ctx, createDDL); err != nil {
		return fmt.Errorf("clickhouse: create table: %w", err)
	}

	for start := 0; start < recordCount; start += chBatchSize {
		end := start + chBatchSize
		if end > recordCount {
			end = recordCount
		}
		if err := c.insertBatch(ctx, start, end); err != nil {
			return err
		}
	}

	c.recordCount.Store(int64(recordCount))
	return nil
}

// insertBatch writes rows [start, end) via a single native-protocol batch,
// which is the most efficient ingestion path for ClickHouse.
func (c *ClickHouseAdapter) insertBatch(ctx context.Context, start, end int) error {
	batch, err := c.conn.PrepareBatch(ctx,
		fmt.Sprintf("INSERT INTO %s (id, payload)", chTable))
	if err != nil {
		return fmt.Errorf("clickhouse: prepare batch: %w", err)
	}

	for i := start; i < end; i++ {
		if err := batch.Append(uint64(i), c.payload); err != nil {
			return fmt.Errorf("clickhouse: append row %d: %w", i, err)
		}
	}

	if err := batch.Send(); err != nil {
		return fmt.Errorf("clickhouse: send batch [%d,%d): %w", start, end, err)
	}
	return nil
}

// DoRead executes a SELECT by a random id drawn from the seeded range.
// The result is scanned and discarded; the intent is to measure read latency.
func (c *ClickHouseAdapter) DoRead(ctx context.Context) error {
	n := c.recordCount.Load()
	if n == 0 {
		return fmt.Errorf("clickhouse: DoRead called before Seed")
	}
	id := uint64(rand.Int63n(n)) //nolint:gosec

	row := c.conn.QueryRow(ctx,
		fmt.Sprintf("SELECT payload FROM %s WHERE id = $1 LIMIT 1", chTable), id)

	var payload string
	if err := row.Scan(&payload); err != nil {
		return fmt.Errorf("clickhouse: read id=%d: %w", id, err)
	}
	return nil
}

// DoWrite inserts a new row with a fresh random payload. ClickHouse is
// append-optimised so INSERT (rather than UPSERT) is the idiomatic write path.
// Deduplication at query time is handled by the MergeTree engine.
func (c *ClickHouseAdapter) DoWrite(ctx context.Context) error {
	n := c.recordCount.Load()
	if n == 0 {
		return fmt.Errorf("clickhouse: DoWrite called before Seed")
	}
	id := uint64(rand.Int63n(n)) //nolint:gosec

	raw := make([]byte, len(c.payload)/2)
	if len(raw) == 0 {
		raw = make([]byte, 8)
	}
	_, _ = crand.Read(raw)
	payload := hex.EncodeToString(raw)

	if err := c.conn.Exec(ctx,
		fmt.Sprintf("INSERT INTO %s (id, payload) VALUES ($1, $2)", chTable),
		id, payload); err != nil {
		return fmt.Errorf("clickhouse: write id=%d: %w", id, err)
	}
	return nil
}

// Close releases the ClickHouse connection pool.
func (c *ClickHouseAdapter) Close() error {
	if c.conn == nil {
		return nil
	}
	if err := c.conn.Close(); err != nil {
		return fmt.Errorf("clickhouse: close: %w", err)
	}
	return nil
}
