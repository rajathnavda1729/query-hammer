# GoBench — Extensible Database Benchmarking Tool

GoBench is a highly concurrent database benchmarking tool written in Go. It tests PostgreSQL, Redis, and ClickHouse under configurable workloads, captures high-fidelity latency metrics (p50 → p99 via HDR Histogram), and generates machine-readable JSON results plus visual HTML comparison reports.

---

## When to Use This Tool

GoBench answers one class of question: **"Given this data model and this query pattern, how does this database behave under N concurrent clients sustained over time?"**

### Good fits

| Goal | Example question |
|---|---|
| Cross-database comparison | "Is Postgres or ClickHouse faster for our booking-history lookup at 20 workers?" |
| Before/after regression detection | "Did upgrading Redis from 7.0 to 7.4 change p99 latency?" |
| Index / schema impact | "Does adding an index on `user_id, created_at DESC` move p99 from 40ms to 4ms?" |
| Concurrency scaling | "Where does throughput flatten as workers grow from 5 → 10 → 20 → 50?" |
| Read/write ratio sensitivity | "How does a 50/50 read-write mix compare to 80/20 on the same schema?" |
| Configuration tuning | "Does increasing the Postgres connection pool from 10 → 40 help under heavy write load?" |

### Not the right tool for

| What you need | Use instead |
|---|---|
| Correctness / data integrity testing | Integration tests, contract tests |
| Query plan analysis | `EXPLAIN ANALYZE`, `pg_stat_statements`, `EXPLAIN (ANALYZE, BUFFERS)` |
| End-to-end application benchmarking (HTTP tier included) | k6, Gatling, wrk, vegeta |
| Complex multi-step transactions or stored procedures | pgbench custom scripts, sysbench |
| Schema migration performance | Migration tooling with manual timing |
| Production traffic replay | Shadowtraffic, Toxiproxy |
| Correctness under concurrent writes (linearizability) | Jepsen |
| Capacity planning with growth modelling | Observability stack + load testing at scale |

### Important caveat on synthetic workloads

The default `kv` scenario (the current built-in workload) uses a flat `(id, payload)` table with random primary-key lookups. This is a **synthetic microbenchmark**: it tells you about raw engine throughput for a single-row point lookup but does **not** reflect real-application behaviour, because:

- Production reads usually scan **secondary indexes**, not primary keys
- Production reads often fetch **multiple related rows** (list queries, range scans)
- Production writes have **temporal locality** — recent rows are hotter
- Redis production usage often involves **pipelining and compound data structures**

Domain-specific scenarios (e.g. `booking_history`) are being added to close this gap. See the [Workload Scenarios](#workload-scenarios) section.

---

## Features

- **Pluggable adapters** — Postgres, Redis, ClickHouse, and a zero-dependency Mock adapter
- **Accurate latency tracking** — HDR Histogram (no GC-pausing slice appends)
- **Separated read/write stats** — independent percentile distributions per operation class
- **Execution phases** — Init → Seed → Warmup (discarded) → Steady-state → Teardown
- **Live progress** — per-second ops/s counter streamed to stderr during the run
- **JSON output** — every run produces `results/<run_id>.json`
- **HTML comparison reports** — side-by-side Chart.js charts with regression/improvement highlighting

---

## Quickstart

### 1. Start the databases

```bash
docker compose up -d
```

This spins up Postgres 16 (`:5432`), Redis 7 (`:6379`), and ClickHouse 24 (`:9000` / `:8123`).

### 2. Build

```bash
make build
# or
go build -o gobench ./cmd/gobench/
```

### 3. Run a benchmark

```bash
# Postgres
./gobench run --config configs/pg_workload.yaml

# Redis
./gobench run --config configs/redis_workload.yaml

# ClickHouse
./gobench run --config configs/ch_workload.yaml

# Mock (no DB required — great for testing the tool itself)
./gobench run --config configs/sample_workload.yaml
```

### 4. Compare two runs

```bash
./gobench compare \
  --baseline  results/<run_a>.json \
  --candidate results/<run_b>.json \
  --output    comparison_report.html

open comparison_report.html
```

---

## CLI Reference

### `gobench run`

| Flag | Default | Description |
|---|---|---|
| `--config` | *(required)* | Path to a YAML or JSON workload file |
| `--adapter` | *(from config)* | Override the adapter (e.g. `mock`, `postgres`, `redis`, `clickhouse`) |
| `--output-dir` | `./results` | Directory where `<run_id>.json` is written |
| `--log-level` | `info` | Log verbosity: `debug`, `info`, `warn`, `error` |

### `gobench compare`

| Flag | Default | Description |
|---|---|---|
| `--baseline` | *(required)* | Path to the baseline JSON result file |
| `--candidate` | *(required)* | Path to the candidate JSON result file |
| `--output` | `comparison_report.html` | Output path for the HTML report |
| `--log-level` | `info` | Log verbosity |

---

## Workload Config

Workload files are YAML (or JSON). All fields:

```yaml
name: postgres-baseline          # label embedded in the run ID
adapter: postgres                # adapter name (postgres | redis | clickhouse | mock)
connection_string: "postgres://gobench:gobench@localhost:5432/gobench?sslmode=disable"

concurrency: 20                  # parallel worker goroutines
duration: 30s                    # steady-state (metric-recording) duration
warmup_duration: 5s              # warmup phase — results discarded

record_count: 100000             # rows/keys seeded before the run
read_ratio: 0.7                  # fraction of ops that are reads (0.0–1.0)
payload_size_bytes: 256          # byte size of each write payload
```

Default connection strings:

| Adapter | Connection string |
|---|---|
| Postgres | `postgres://gobench:gobench@localhost:5432/gobench?sslmode=disable` |
| Redis | `redis://localhost:6379/0` |
| ClickHouse | `clickhouse://gobench:gobench@localhost:9000/gobench` |

---

## Output Format

Each run writes `results/<run_id>.json`:

```json
{
  "run_id": "postgres_postgres-baseline_20260321T050134_db60",
  "database": "postgres",
  "concurrency": 20,
  "duration_sec": 30,
  "total_ops": 351330,
  "throughput_ops": 11711.0,
  "errors": 0,
  "read_stats": {
    "count": 245931,
    "errors": 0,
    "latency_percentiles_ms": { "min": 0.3, "p50": 1.08, "p90": 2.0, "p95": 2.4, "p99": 2.92, "max": 45.0 }
  },
  "write_stats": {
    "count": 105399,
    "errors": 0,
    "latency_percentiles_ms": { "min": 0.6, "p50": 2.78, "p90": 5.0, "p95": 5.8, "p99": 6.50, "max": 60.0 }
  }
}
```

---

## Workload Scenarios

A **scenario** defines the domain model, seed logic, read pattern, and write pattern. The adapter field selects the database engine; the scenario field selects what is being tested inside it. Scenarios are adapter-aware — each database implements them differently.

| Scenario | Status | What it tests |
|---|---|---|
| `kv` *(default)* | Stable | Single-row point lookup by primary key; flat `(id, payload)` table |
| `booking_history` | Planned | User's booking timeline; secondary-index range scan + append write |

### `kv` — Key-Value (default)

All existing workload configs use this scenario implicitly. Every read is a random PK lookup; every write is an upsert with a random payload.

### `booking_history` *(coming in Phase 10–12)*

Models a realistic booking service history query: "fetch the last 20 bookings for a user". Each adapter implements the scenario in the idiomatic way for its engine:

| Adapter | Read | Write |
|---|---|---|
| Postgres | `SELECT … WHERE user_id = ? ORDER BY created_at DESC LIMIT 20` on a secondary index | `INSERT INTO bookings` |
| Redis | `ZREVRANGE user:{id}:bookings 0 19` + pipelined `HGETALL booking:{id}` | `ZADD` + `HSET` |
| ClickHouse | `SELECT … FROM booking_events WHERE user_id = ? ORDER BY event_time DESC LIMIT 20` | Append-only `INSERT INTO booking_events` |

Config example (once available):

```yaml
name: postgres-booking-history
adapter: postgres
scenario: booking_history
connection_string: "postgres://gobench:gobench@localhost:5432/gobench?sslmode=disable"

concurrency: 20
duration: 30s
warmup_duration: 5s

record_count: 10000      # number of distinct users seeded
bookings_per_user: 50    # bookings seeded per user (500k total rows)
read_ratio: 0.8
```

---

## Architecture

```
cmd/gobench/          CLI entrypoint — flag parsing, slog setup, pipeline wiring
internal/
  adapter/            DBAdapter interface + factory registry
    mock.go           Zero-dependency test adapter with configurable delay
    postgres.go       PostgreSQL via database/sql + lib/pq
    redis.go          Redis via go-redis/v9
    clickhouse.go     ClickHouse via clickhouse-go/v2 (native protocol)
  engine/
    runner.go         Init→Seed→Warmup→SteadyState phases; worker pool
  metrics/
    collector.go      Collector goroutine; separate read/write HDR Histograms
    types.go          OperationResult, OperationStats, BenchmarkSummary
    runid.go          Unique run ID generation
  config/
    config.go         YAML/JSON workload config parser + validation
  report/
    json.go           WriteJSON — serialise BenchmarkSummary to file
    compare.go        CompareRuns — load two JSON files, compute deltas
    html.go           WriteHTML — render Chart.js comparison report
    templates/
      report.html     Embedded dark-mode HTML template
configs/              Sample workload files (pg, redis, clickhouse, mock)
results/              Run output directory (git-ignored)
docker-compose.yml    Postgres 16 + Redis 7 + ClickHouse 24
```

**Concurrency model:**

```
Main goroutine  ──► Runner.Run()
                      ├─ N worker goroutines ──► resultsChan (buffered 100k)
                      └─ Collector goroutine  ◄── resultsChan ──► HDR Histogram
                           └─ LiveOps() ◄── progress ticker (1s)
```

Workers never write to the histogram directly — they push `OperationResult` values onto a channel, keeping the hot path lock-free.

---

## Development

```bash
# Run all unit tests (integration tests skip without env vars)
make test

# Run integration tests (requires Docker containers)
make integration-test

# Lint (requires golangci-lint)
make lint

# Build release binary
make build
```

### Integration test environment variables

| Variable | Example |
|---|---|
| `POSTGRES_DSN` | `postgres://gobench:gobench@localhost:5432/gobench?sslmode=disable` |
| `REDIS_DSN` | `redis://localhost:6379/1` |
| `CLICKHOUSE_DSN` | `clickhouse://gobench:gobench@localhost:9000/gobench` |

### Adding a new adapter

1. Create `internal/adapter/<name>.go` in `package adapter`
2. Implement all five `DBAdapter` methods
3. Register in `init()`: `Register("<name>", func() DBAdapter { return &YourAdapter{} })`
4. Add a workload config to `configs/`
5. Write integration tests gated on an env-var DSN

---

## License

MIT
