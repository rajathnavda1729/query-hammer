# GoBench — Extensible Database Benchmarking Tool

GoBench is a highly concurrent database benchmarking tool written in Go. It tests PostgreSQL, Redis, and ClickHouse under configurable workloads, captures high-fidelity latency metrics (p50 → p99 via HDR Histogram), and generates machine-readable JSON results plus visual HTML comparison reports.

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
