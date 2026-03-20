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
