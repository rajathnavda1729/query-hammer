# GoBench - Design Decisions & Resolved Questions

This document captures design decisions made during project planning, resolving ambiguities in the original specification.

---

## DQ-1: Separate Histograms for Read vs. Write

**Question:** Should the collector maintain one shared histogram or separate ones per operation type?

**Decision:** **Separate histograms.** Read and write latency distributions are fundamentally different (reads are typically faster, writes involve WAL/fsync). A single mixed histogram hides both profiles. The `BenchmarkSummary` output will contain `read_stats` and `write_stats` as distinct objects, each with their own percentile breakdown.

---

## DQ-2: Channel Backpressure Strategy

**Question:** What happens when `resultsChan` fills up at very high throughput?

**Decision:** **Accept implicit backpressure.** The channel is sized at 100,000 entries. If the collector falls behind, workers block on channel send, which slightly inflates measured latency. This is acceptable because:
- It prevents unbounded memory growth
- The inflation is minimal (channel send/receive is ~50ns)
- At truly extreme throughput, the backpressure is a realistic reflection of system behavior

If benchmarks show the engine overhead exceeding 100us at 10k workers (UC-9), we'll revisit with sharded channels (one per N workers, merged at collection time).

---

## DQ-3: Warmup Phase Isolation

**Question:** How does the warmup phase avoid contaminating steady-state metrics?

**Decision:** **Separate context + disposable collector.** The warmup phase:
1. Creates a `context.WithTimeout(warmupDuration)` separate from the main context
2. Uses a separate `warmupChan` that feeds a no-op drain goroutine (reads and discards)
3. After warmup context expires, all workers exit, warmup channel is drained and closed
4. Main context starts, fresh `resultsChan` is created, real collector begins

This ensures zero metric contamination. The alternative (single context with a "recording" flag) introduces a race condition on the flag read.

---

## DQ-4: Connection Pool Sizing

**Question:** How should adapter connection pools be sized relative to concurrency?

**Decision:** **Pool size = concurrency level** with idle connections at 50% of that.

| Database | Pool Config |
|----------|------------|
| Postgres | `SetMaxOpenConns(concurrency)`, `SetMaxIdleConns(concurrency/2)`, `SetConnMaxLifetime(5m)` |
| Redis | `PoolSize: concurrency`, `MinIdleConns: concurrency/4` |
| ClickHouse | Native pool config matching concurrency |

The adapter receives concurrency as part of its config. This is a new parameter to add to `DBAdapter.Init` or passed via a separate `AdapterConfig` struct. Decision: extend `Init` to accept a config struct rather than just a connection string.

**Updated Init signature:**
```go
type AdapterConfig struct {
    ConnectionString string
    Concurrency      int
    PayloadSizeBytes int
}

type DBAdapter interface {
    Init(ctx context.Context, cfg AdapterConfig) error
    Seed(ctx context.Context, recordCount int) error
    DoRead(ctx context.Context) error
    DoWrite(ctx context.Context) error
    Close() error
}
```

This is a refinement over the original spec's `Init(ctx, connectionString)` — it gives adapters the information they need to configure pools and payloads correctly.

---

## DQ-5: Comparison Report Logic

**Question:** What does "delta" mean in the comparison report, and how are regressions identified?

**Decision:** Deltas are computed as both absolute and percentage differences. Specifically:

```
delta_abs = candidate_value - baseline_value
delta_pct = ((candidate_value - baseline_value) / baseline_value) * 100
```

For **latency** metrics, an increase is a regression (higher is worse).
For **throughput**, a decrease is a regression (lower is worse).

**Visual encoding in HTML:**
- Regression: red background, upward arrow for latency / downward arrow for throughput
- Improvement: green background, opposite arrows
- Neutral (within 5%): gray, no arrow

**Handling different concurrency levels:** The report will display a warning banner if baseline and candidate have different concurrency levels, but will still compute deltas. Normalization (e.g., throughput per worker) is shown alongside raw numbers.

---

## DQ-6: Config Format Choice

**Question:** YAML or JSON for workload configuration?

**Decision:** **YAML as primary, JSON as fallback.** YAML is more human-friendly for config files (supports comments, less syntactic noise). The config parser will detect format by file extension (`.yaml`/`.yml` vs `.json`) and use the appropriate decoder. Internal serialization (report output) remains JSON.

---

## DQ-7: RunID Generation

**Question:** How are benchmark runs uniquely identified?

**Decision:** `RunID = <adapter>_<config_name>_<timestamp>_<random4>`

Example: `postgres_read-heavy_20260321T143022_a7f3`

This gives runs human-readable identity while avoiding collisions. The timestamp is UTC, formatted as compact ISO 8601. The random suffix is 4 hex characters from `crypto/rand`.

---

## DQ-8: Seed Idempotency

**Question:** How should Seed behave when run multiple times?

**Decision:** **Drop and recreate.** Each adapter's `Seed` method:
1. Drops the target table/flushes the key space (within a benchmark-specific namespace)
2. Recreates the schema
3. Inserts `recordCount` fresh rows/keys

This ensures deterministic starting conditions. Adapters use a fixed table/key prefix (`gobench_`) to avoid accidentally destroying user data.

---

## DQ-9: CLI Structure

**Question:** Subcommands or flat flags?

**Decision:** **Two subcommands:**

```
gobench run    --config workload.yaml --adapter postgres --output-dir ./results/
gobench compare --baseline run1.json --candidate run2.json --output comparison.html
```

`run` executes a benchmark. `compare` generates an HTML report from two JSON result files. This keeps the two workflows cleanly separated. Implementation uses Go's standard `flag` package with `flag.NewFlagSet` per subcommand (no external CLI frameworks).

---

## DQ-10: Graceful Shutdown Sequence

**Question:** What is the exact shutdown order to prevent data loss or goroutine leaks?

**Decision:** Strict ordering:

```
1. Main context expires (duration elapsed) or receives SIGINT
2. All workers detect ctx.Done(), finish current operation, exit
3. wg.Wait() blocks until all workers have returned
4. Engine closes resultsChan
5. Collector's `for range resultsChan` loop drains remaining items and exits
6. Collector.Summary() is called to extract final metrics
7. Report is written
8. Adapter.Close() is called
```

The engine also registers a `signal.Notify` handler for SIGINT/SIGTERM to cancel the context on interrupt, enabling clean shutdown on Ctrl+C.
