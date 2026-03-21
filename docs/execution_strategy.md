# GoBench - Phase-wise Execution Strategy

## Phase 1: Foundation (Scaffold + Core Interfaces)

### Objective
Set up the Go module, directory structure, core interfaces, and configuration system.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 1.1 | `go mod init github.com/rajathnavadapr/query-hammer` | `go.mod` |
| 1.2 | Create directory skeleton (`cmd/gobench/`, `internal/{adapter,engine,metrics,config,report}/`) | Empty packages with `package` declarations |
| 1.3 | Define `DBAdapter` interface in `internal/adapter/adapter.go` | Interface + factory registry |
| 1.4 | Define config structs + YAML parser in `internal/config/config.go` | `WorkloadConfig` struct |
| 1.5 | Define metric types (`OperationResult`, `OperationStats`, `BenchmarkSummary`) in `internal/metrics/types.go` | Shared data structures |
| 1.6 | Create sample workload config `configs/sample_workload.yaml` | Reference config file |
| 1.7 | Stub `cmd/gobench/main.go` with flag parsing (config path, adapter name, output dir) | Compilable entrypoint |

### Exit Criteria
- `go build ./cmd/gobench/` compiles without errors
- `go vet ./...` passes
- Directory structure matches project-standards rule

---

## Phase 2: Engine + MockAdapter (Core Loop)

### Objective
Build the execution engine and validate the concurrency model using a mock adapter.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 2.1 | Implement `MockAdapter` with configurable delay and error rate | `internal/adapter/mock.go` |
| 2.2 | Implement `Runner` struct with Init/Seed/Warmup/SteadyState/Teardown phases | `internal/engine/runner.go` |
| 2.3 | Implement worker pool: goroutines selecting between read/write based on ratio, respecting `ctx.Done()` | Worker loop in runner |
| 2.4 | Wire `resultsChan` (buffered, 100k) between workers and collector | Channel plumbing |
| 2.5 | Implement warmup phase: run workers for `warmup_duration` with a separate context, discard metrics | Warmup isolation |
| 2.6 | Implement graceful shutdown: `wg.Wait()` -> close channel -> collector drains | Clean exit path |
| 2.7 | Unit tests: context cancellation stops within tolerance, worker count matches config | `internal/engine/runner_test.go` |

### Exit Criteria
- Mock benchmark runs for configured duration and stops cleanly
- Worker count verified via test
- No goroutine leaks (use `goleak` or manual check)

---

## Phase 3: Metrics Collector (HDR Histogram)

### Objective
Build the metrics collector with accurate latency tracking and separate read/write histograms.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 3.1 | Add `hdrhistogram-go` dependency | `go.sum` update |
| 3.2 | Implement `Collector` struct: owns read/write histograms + atomic counters | `internal/metrics/collector.go` |
| 3.3 | Collector goroutine: `for res := range resultsChan` routing to correct histogram | Drain loop |
| 3.4 | Implement `Collector.Summary()` method: extracts p50/p90/p95/p99/min/max from histograms | `BenchmarkSummary` construction |
| 3.5 | Generate unique `RunID` per execution (timestamp + random suffix) | `internal/metrics/runid.go` |
| 3.6 | Unit tests: feed synthetic results, verify percentile accuracy, verify count accuracy | `internal/metrics/collector_test.go` |
| 3.7 | Unit tests: verify read/write stats are separated correctly | Split histogram validation |

### Exit Criteria
- Known latency distribution fed in, expected percentiles come out (within 1% tolerance)
- Read and write stats isolated
- Zero-error and high-error scenarios both produce correct summaries

---

## Phase 4: JSON Report Output

### Objective
Serialize benchmark results to JSON and wire the full pipeline end-to-end.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 4.1 | Implement `WriteJSON(summary BenchmarkSummary, outputDir string) error` | `internal/report/json.go` |
| 4.2 | Wire main.go: config parse -> adapter init -> runner execute -> collector summarize -> write JSON | End-to-end pipeline |
| 4.3 | Add `--output-dir` CLI flag, default to `./results/` | CLI integration |
| 4.4 | Unit test: serialize and deserialize BenchmarkSummary roundtrip | `internal/report/json_test.go` |
| 4.5 | End-to-end test: run with MockAdapter, verify JSON file exists and is valid | Integration validation |

### Exit Criteria
- `./gobench --config configs/sample_workload.yaml --adapter mock` produces `results/<run_id>.json`
- JSON is well-formed and contains all expected fields

---

## Phase 5: Postgres Adapter (First Real DB)

### Objective
Implement the first real database adapter and validate against Docker.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 5.1 | Create `docker-compose.yml` with Postgres 16 (port 5432) | Docker infrastructure |
| 5.2 | Implement `PostgresAdapter.Init`: connection pool + ping | `internal/adapter/postgres.go` |
| 5.3 | Implement `PostgresAdapter.Seed`: create table + batch insert N rows | Idempotent seeding |
| 5.4 | Implement `PostgresAdapter.DoRead`: `SELECT` by random primary key | Random read |
| 5.5 | Implement `PostgresAdapter.DoWrite`: `INSERT` or `UPDATE` with random payload | Random write |
| 5.6 | Implement `PostgresAdapter.Close`: close `*sql.DB` | Clean teardown |
| 5.7 | Integration tests: seed + verify row count, read returns data, write persists | `internal/adapter/postgres_test.go` |
| 5.8 | Full run: `./gobench --adapter postgres --config configs/pg_workload.yaml` | Verified JSON output |

### Exit Criteria
- All adapter interface methods work against real Postgres
- Benchmark produces valid JSON with realistic latency numbers
- Seed is idempotent (running twice doesn't fail)

---

## Phase 6: Redis + ClickHouse Adapters

### Objective
Add remaining database adapters following the established pattern.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 6.1 | Add Redis and ClickHouse to `docker-compose.yml` | Extended infrastructure |
| 6.2 | Implement `RedisAdapter` (Init/Seed with SET, DoRead with GET, DoWrite with SET) | `internal/adapter/redis.go` |
| 6.3 | Implement `ClickHouseAdapter` (Init/Seed batch insert, DoRead SELECT, DoWrite INSERT) | `internal/adapter/clickhouse.go` |
| 6.4 | Integration tests for both adapters | `redis_test.go`, `clickhouse_test.go` |
| 6.5 | Register both in the adapter factory map | Factory update |

### Exit Criteria
- All three databases produce valid benchmark JSON
- Adapter implementations are consistent in structure

---

## Phase 7: HTML Report + Comparison

### Objective
Build the visual comparison report for analyzing two benchmark runs.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 7.1 | Design HTML template with Chart.js integration (bar charts for latency, throughput) | `internal/report/templates/report.html` |
| 7.2 | Implement `CompareRuns(fileA, fileB string) ComparisonData` | Comparison logic |
| 7.3 | Compute deltas: absolute difference, percentage change, regression/improvement flag | Delta calculation |
| 7.4 | Implement `WriteHTML(data ComparisonData, outputPath string) error` | `internal/report/html.go` |
| 7.5 | Add `compare` subcommand to CLI: `./gobench compare --baseline run1.json --candidate run2.json` | CLI integration |
| 7.6 | Unit tests: known inputs produce expected deltas | `internal/report/html_test.go` |
| 7.7 | Visual validation: open generated HTML in browser, verify charts render | Manual check |

### Exit Criteria
- `./gobench compare` produces `comparison_report.html`
- Charts display latency percentiles side-by-side
- Regressions highlighted in red, improvements in green
- Delta percentages accurate

---

## Phase 8: Polish + Documentation

### Objective
Production-readiness: error handling, logging, CI, documentation.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 8.1 | Add structured logging (`log/slog` from Go 1.21+) | Consistent log output |
| 8.2 | Add input validation for config (concurrency > 0, duration > 0, valid adapter name) | Config validator |
| 8.3 | Add progress output during benchmark (live ops/sec counter to stderr) | UX improvement |
| 8.4 | Write `README.md` with usage, quickstart, architecture diagram | Documentation |
| 8.5 | Add `Makefile` with targets: `build`, `test`, `integration-test`, `lint` | Build automation |
| 8.6 | Add GitHub Actions CI workflow (lint + unit tests) | `.github/workflows/ci.yml` |
| 8.7 | Final cleanup: remove dead code, verify `go vet`, `staticcheck` clean | Code quality |

### Exit Criteria
- README provides clear quickstart path
- CI passes on all unit tests
- `make build && make test` works from clean clone

---

## Phase 9: Scenario Architecture

### Objective
Introduce the `scenario` concept to the config and adapter layer without breaking any existing behaviour. All current workloads continue to work as-is under the implicit `"kv"` scenario.

### Background
The current `DBAdapter` interface hardcodes a single synthetic KV workload into every adapter. To support domain-specific use cases (e.g. `booking_history`) the config must carry a scenario name and the adapters must dispatch to scenario-specific Seed/DoRead/DoWrite implementations. The engine and metrics layers are untouched.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 9.1 | Add `Scenario string` field to `WorkloadConfig` (`yaml:"scenario"`); default empty string treated as `"kv"` | `internal/config/config.go` |
| 9.2 | Add `UserCount int` and `BookingsPerUser int` fields to `WorkloadConfig`; validate only when `scenario == "booking_history"` | `internal/config/config.go` |
| 9.3 | Add `Scenario`, `UserCount`, `BookingsPerUser` to `AdapterConfig`; populate from `WorkloadConfig` in `cmd/gobench/main.go` | `internal/adapter/adapter.go`, `cmd/gobench/main.go` |
| 9.4 | Add scenario dispatch helpers to each adapter: `func (a *XAdapter) seedKV(...)`, `func (a *XAdapter) seedBookingHistory(...)` etc.; Seed/DoRead/DoWrite switch on `cfg.Scenario` | All adapter files |
| 9.5 | Ensure unknown scenario name returns a descriptive error from each adapter's `Seed` call | Error path |
| 9.6 | Update `configs/pg_workload.yaml`, `redis_workload.yaml`, `ch_workload.yaml` to explicitly set `scenario: kv` | Config files |
| 9.7 | Unit test: config with `scenario: booking_history` parses and validates correctly; missing `record_count` still errors | `internal/config/config_test.go` |
| 9.8 | Unit test: mock adapter returns error for unknown scenario | `internal/adapter/mock_test.go` |

### Exit Criteria
- [ ] `go build ./...` and `go vet ./...` pass with no changes to existing behaviour
- [ ] `make test` green
- [ ] All existing workload configs run without modification
- [ ] Unknown scenario name produces a clear error message, not a panic

---

## Phase 10: Postgres `booking_history` Scenario

### Objective
Implement the `booking_history` scenario for the Postgres adapter using a normalised two-table schema and a secondary-index range-scan read.

### Data Model

```sql
CREATE TABLE bh_users (
    user_id     UUID PRIMARY KEY,
    name        TEXT NOT NULL,
    email       TEXT NOT NULL
);

CREATE TABLE bh_bookings (
    booking_id   UUID        PRIMARY KEY,
    user_id      UUID        NOT NULL REFERENCES bh_users(user_id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    status       TEXT        NOT NULL,  -- 'confirmed' | 'cancelled' | 'completed'
    venue        TEXT        NOT NULL,
    amount_cents INT         NOT NULL
);

CREATE INDEX bh_bookings_user_created
    ON bh_bookings (user_id, created_at DESC);
```

**DoRead:** `SELECT booking_id, created_at, status, venue, amount_cents FROM bh_bookings WHERE user_id = $1 ORDER BY created_at DESC LIMIT 20`

**DoWrite:** `INSERT INTO bh_bookings (booking_id, user_id, created_at, status, venue, amount_cents) VALUES ($1, $2, now(), $3, $4, $5)`

### Subtasks

| # | Task | Output |
|---|------|--------|
| 10.1 | Implement `seedBookingHistory` in `postgres.go`: DROP/CREATE `bh_users` + `bh_bookings`, batch-insert `UserCount` users and `UserCount × BookingsPerUser` bookings | `internal/adapter/postgres.go` |
| 10.2 | Store seeded user UUIDs in a slice on the adapter struct for random selection during reads/writes | Adapter struct field |
| 10.3 | Implement `doReadBookingHistory`: select random user UUID, execute the LIMIT 20 secondary-index query, scan results | `postgres.go` |
| 10.4 | Implement `doWriteBookingHistory`: select random user UUID, insert one booking row with randomised fields | `postgres.go` |
| 10.5 | Wire dispatch into `Seed`, `DoRead`, `DoWrite` switch blocks | `postgres.go` |
| 10.6 | Add `configs/pg_booking.yaml` with `scenario: booking_history`, `record_count: 10000`, `bookings_per_user: 50` | `configs/pg_booking.yaml` |
| 10.7 | Integration test: seed verifies `bh_users` row count = UserCount and `bh_bookings` row count ≈ UserCount × BookingsPerUser | `internal/adapter/postgres_test.go` |
| 10.8 | Integration test: DoRead returns no error and the query plan uses the secondary index (verify via `EXPLAIN`) | `postgres_test.go` |
| 10.9 | Integration test: DoWrite inserts a new row verifiable by a follow-up count query | `postgres_test.go` |
| 10.10 | Full run: `./gobench run --config configs/pg_booking.yaml` produces valid JSON with realistic latency | Manual verification |

### Exit Criteria
- [ ] Seed is idempotent (running twice doesn't fail or double-insert)
- [ ] `EXPLAIN` confirms the secondary index `bh_bookings_user_created` is used for DoRead
- [ ] Integration tests pass against local Docker Postgres
- [ ] JSON output contains non-zero read/write counts and sub-100ms p99

---

## Phase 11: Redis `booking_history` Scenario

### Objective
Implement the `booking_history` scenario for the Redis adapter using sorted sets (booking timeline) and hashes (booking detail), with a pipelined multi-key read.

### Data Model

```
# One sorted set per user — members are booking IDs, score is Unix epoch (ms)
ZADD user:{user_id}:bookings {timestamp_ms} {booking_id}

# One hash per booking
HSET booking:{booking_id}
     user_id      {uuid}
     status       confirmed
     venue        "..."
     amount_cents 5000
     created_at   {iso8601}
```

**DoRead:** `ZREVRANGE user:{user_id}:bookings 0 19` → pipeline of `HGETALL booking:{id}` for each result

**DoWrite:** `ZADD user:{user_id}:bookings {now_ms} {new_booking_id}` + `HSET booking:{new_booking_id} …`

### Subtasks

| # | Task | Output |
|---|------|--------|
| 11.1 | Implement `seedBookingHistory` in `redis.go`: for each of `UserCount` users, `ZADD` `BookingsPerUser` entries and `HSET` each booking detail | `internal/adapter/redis.go` |
| 11.2 | Store seeded user ID strings in a slice on the adapter struct | Adapter struct field |
| 11.3 | Implement `doReadBookingHistory`: select random user, `ZREVRANGE` top 20, pipeline `HGETALL` for each booking ID, drain results | `redis.go` |
| 11.4 | Implement `doWriteBookingHistory`: select random user, generate UUID booking ID, `ZADD` + `HSET` in a pipeline | `redis.go` |
| 11.5 | Wire dispatch into `Seed`, `DoRead`, `DoWrite` switch blocks | `redis.go` |
| 11.6 | Add `configs/redis_booking.yaml` | `configs/redis_booking.yaml` |
| 11.7 | Integration test: after seed, `ZCARD user:{id}:bookings` == BookingsPerUser for a sample user | `internal/adapter/redis_test.go` |
| 11.8 | Integration test: DoRead returns no error; result count ≤ 20 | `redis_test.go` |
| 11.9 | Integration test: DoWrite increments ZCARD by 1 for the target user | `redis_test.go` |
| 11.10 | Full run: `./gobench run --config configs/redis_booking.yaml` produces valid JSON | Manual verification |

### Exit Criteria
- [ ] Pipeline is used for multi-key read (single round-trip for HGETALL batch)
- [ ] Seed is idempotent (DEL all user/booking keys before re-seeding)
- [ ] Integration tests pass
- [ ] Latency numbers reflect the pipelined multi-key read cost, not just a single GET

---

## Phase 12: ClickHouse `booking_history` Scenario

### Objective
Implement the `booking_history` scenario for the ClickHouse adapter using an append-only denormalized event table with partition-aware seeding.

### Data Model

```sql
CREATE TABLE bh_booking_events (
    event_time   DateTime,
    user_id      UUID,
    booking_id   UUID,
    status       String,
    venue        String,
    amount_cents Int64
) ENGINE = MergeTree()
  PARTITION BY toYYYYMM(event_time)
  ORDER BY (user_id, event_time);
```

**DoRead:** `SELECT booking_id, event_time, status, venue, amount_cents FROM bh_booking_events WHERE user_id = $1 ORDER BY event_time DESC LIMIT 20`

**DoWrite:** `INSERT INTO bh_booking_events (event_time, user_id, booking_id, status, venue, amount_cents) VALUES (now(), $1, $2, $3, $4, $5)`

### Subtasks

| # | Task | Output |
|---|------|--------|
| 12.1 | Implement `seedBookingHistory` in `clickhouse.go`: DROP/CREATE `bh_booking_events`, bulk-insert via native batch protocol in `chBatchSize` chunks | `internal/adapter/clickhouse.go` |
| 12.2 | Spread seed data across 3 months of `event_time` values to create multiple partitions (realistic for ClickHouse) | Seed logic |
| 12.3 | Store seeded user UUID strings in a slice on the adapter struct | Adapter struct field |
| 12.4 | Implement `doReadBookingHistory`: select random user UUID, execute LIMIT 20 ORDER BY query, scan results | `clickhouse.go` |
| 12.5 | Implement `doWriteBookingHistory`: select random user UUID, insert one event row via `conn.Exec` | `clickhouse.go` |
| 12.6 | Wire dispatch into `Seed`, `DoRead`, `DoWrite` switch blocks | `clickhouse.go` |
| 12.7 | Add `configs/ch_booking.yaml` | `configs/ch_booking.yaml` |
| 12.8 | Integration test: after seed, `SELECT count() FROM bh_booking_events` == UserCount × BookingsPerUser | `internal/adapter/clickhouse_test.go` |
| 12.9 | Integration test: DoRead returns no error; row count ≤ 20 | `clickhouse_test.go` |
| 12.10 | Integration test: DoWrite completes without error; count increases | `clickhouse_test.go` |
| 12.11 | Full run: `./gobench run --config configs/ch_booking.yaml` produces valid JSON | Manual verification |

### Exit Criteria
- [ ] Native batch protocol used for seeding (not row-by-row Exec)
- [ ] Seed spans multiple partitions (at least 2 distinct `toYYYYMM` values)
- [ ] Integration tests pass
- [ ] Latency numbers are plausible for ClickHouse columnar reads

---

## Phase 13: Cross-Database Comparison + Documentation

### Objective
Run all three `booking_history` adapters, produce comparison reports, and document the scenario system end-to-end.

### Subtasks

| # | Task | Output |
|---|------|--------|
| 13.1 | Run `pg_booking.yaml`, `redis_booking.yaml`, `ch_booking.yaml` at identical concurrency and duration; save result JSONs | `results/` |
| 13.2 | Generate `gobench compare` reports: Postgres vs Redis, Postgres vs ClickHouse, Redis vs ClickHouse | Three HTML reports |
| 13.3 | Add `## Workload Scenarios` section to `README.md` documenting the `scenario` config field, per-adapter data models, and new config keys (`bookings_per_user`) | `README.md` |
| 13.4 | Update `docs/execution_strategy.md` to mark Phases 9–12 complete | Documentation |
| 13.5 | Add `make bench-booking` Makefile target that runs all three booking configs sequentially and prints result paths | `Makefile` |
| 13.6 | Update CI workflow to run `booking_history` integration tests when DSN env vars are present | `.github/workflows/ci.yml` |
| 13.7 | Add `Adding a new scenario` guide to README developer section (mirrors `Adding a new adapter`) | `README.md` |

### Exit Criteria
- [ ] Three `booking_history` result JSONs committed to `results/examples/` as reference outputs
- [ ] At least one cross-database comparison HTML report committed to `docs/`
- [ ] `make bench-booking` runs end-to-end from a clean Docker environment
- [ ] README documents the scenario field and both scenarios clearly
- [ ] CI green
