# GoBench - Testing Strategy & Benchmark Use Cases

## 1. Testing Layers

### Layer 1: Unit Tests (No I/O, No Docker)

Run on every commit. Fast, deterministic, no external dependencies.

| Area | What is tested | How |
|------|---------------|-----|
| Config parser | Valid/invalid YAML parsing, default values, edge cases | Table-driven tests with fixture files |
| Collector | Histogram accuracy, counter correctness, read/write separation | Synthetic `OperationResult` streams |
| Runner | Context cancellation timing, worker spawn/exit, phase transitions | MockAdapter with controlled delays |
| Report (JSON) | Serialization roundtrip, field presence, numeric precision | Marshal/unmarshal with known data |
| Report (HTML) | Template renders without errors, comparison delta math | Known `ComparisonData` inputs |
| Adapter factory | Known name resolves, unknown name returns error | Registry lookup tests |

### Layer 2: Integration Tests (Docker Required)

Run locally and in CI with Docker. Gated by `//go:build integration` build tag.

| Area | What is tested | How |
|------|---------------|-----|
| Postgres adapter | Full lifecycle: Init -> Seed -> Read -> Write -> Close | Real Postgres in Docker |
| Redis adapter | Full lifecycle with SET/GET operations | Real Redis in Docker |
| ClickHouse adapter | Full lifecycle with batch INSERT/SELECT | Real ClickHouse in Docker |
| Seed idempotency | Running Seed twice doesn't fail or corrupt data | Call Seed(100), then Seed(100) again |
| Connection failures | Adapter returns clear error on unreachable host | Point to wrong port |

### Layer 3: End-to-End Tests (Full Pipeline)

Run the compiled binary as a subprocess and validate outputs.

| Area | What is tested | How |
|------|---------------|-----|
| Mock pipeline | Binary produces valid JSON from mock workload | `exec.Command("./gobench", ...)`, parse output JSON |
| Postgres pipeline | Full benchmark against Docker Postgres | Run binary, validate JSON fields |
| Comparison report | Two JSON files produce valid HTML | Run `./gobench compare`, check HTML file exists and is non-empty |

---

## 2. Benchmark Use Cases

These are the specific workload scenarios to validate and demonstrate GoBench's capabilities.

### UC-1: Read-Heavy Workload (OLTP Read Replica Simulation)

**Goal:** Measure read latency under high concurrency, simulating an application reading from a read replica.

```yaml
name: "read-heavy"
adapter: "postgres"
connection_string: "postgres://bench:bench@localhost:5432/benchdb?sslmode=disable"
concurrency: 100
duration_sec: 60
read_write_ratio: 0.95    # 95% reads, 5% writes
seed_records: 100000
warmup_sec: 5
payload_size_bytes: 256
```

**What to observe:**
- Read p99 latency should remain stable as concurrency increases
- Write latency may be higher due to WAL overhead but should not block reads
- Throughput should scale roughly linearly up to connection pool saturation

---

### UC-2: Write-Heavy Workload (Event Ingestion Simulation)

**Goal:** Measure write throughput and latency under sustained insert pressure, simulating event/log ingestion.

```yaml
name: "write-heavy"
adapter: "postgres"
connection_string: "postgres://bench:bench@localhost:5432/benchdb?sslmode=disable"
concurrency: 200
duration_sec: 60
read_write_ratio: 0.1     # 10% reads, 90% writes
seed_records: 1000
warmup_sec: 5
payload_size_bytes: 512
```

**What to observe:**
- Write p99 latency under sustained pressure
- Whether write throughput degrades over time (WAL accumulation, autovacuum kicks in)
- Error rate should remain 0% unless connection pool is exhausted

---

### UC-3: Balanced Mixed Workload (General OLTP)

**Goal:** Simulate typical application traffic with a balanced mix of reads and writes.

```yaml
name: "mixed-balanced"
adapter: "postgres"
connection_string: "postgres://bench:bench@localhost:5432/benchdb?sslmode=disable"
concurrency: 50
duration_sec: 120
read_write_ratio: 0.7     # 70% reads, 30% writes
seed_records: 50000
warmup_sec: 10
payload_size_bytes: 256
```

**What to observe:**
- Overall throughput and latency distribution
- Read vs. write latency difference (writes expected 2-5x slower)
- Baseline metric for comparison reports

---

### UC-4: High-Concurrency Stress Test

**Goal:** Push the engine and database to their limits to find the breaking point.

```yaml
name: "stress-test"
adapter: "postgres"
connection_string: "postgres://bench:bench@localhost:5432/benchdb?sslmode=disable"
concurrency: 5000
duration_sec: 30
read_write_ratio: 0.8
seed_records: 100000
warmup_sec: 5
payload_size_bytes: 128
```

**What to observe:**
- At what concurrency level does p99 latency spike?
- Does error rate increase (connection refused, pool exhaustion)?
- Does the engine itself introduce overhead (compare with MockAdapter at same concurrency)?

---

### UC-5: In-Memory vs. Disk-Backed Comparison (Redis vs. Postgres)

**Goal:** Compare latency profiles between an in-memory store and a disk-backed RDBMS using identical workload parameters.

```yaml
# Run 1: Redis
name: "kv-redis"
adapter: "redis"
connection_string: "redis://localhost:6379/0"
concurrency: 100
duration_sec: 60
read_write_ratio: 0.8
seed_records: 100000
warmup_sec: 5
payload_size_bytes: 256

# Run 2: Postgres (same params)
name: "kv-postgres"
adapter: "postgres"
connection_string: "postgres://bench:bench@localhost:5432/benchdb?sslmode=disable"
concurrency: 100
duration_sec: 60
read_write_ratio: 0.8
seed_records: 100000
warmup_sec: 5
payload_size_bytes: 256
```

**What to observe:**
- Redis p50 should be significantly lower (sub-millisecond vs. 1-5ms)
- Redis throughput should be 5-20x higher
- Use `./gobench compare` to generate side-by-side HTML report

---

### UC-6: Columnar Analytics Workload (ClickHouse)

**Goal:** Test ClickHouse's write-optimized columnar storage under batch-like ingestion patterns.

```yaml
name: "analytics-clickhouse"
adapter: "clickhouse"
connection_string: "clickhouse://localhost:9000/benchdb"
concurrency: 50
duration_sec: 60
read_write_ratio: 0.2     # 20% reads (aggregation queries), 80% writes
seed_records: 500000
warmup_sec: 10
payload_size_bytes: 512
```

**What to observe:**
- Write throughput should be very high (ClickHouse is optimized for batch inserts)
- Read latency for aggregation queries
- How it compares to Postgres for analytical-style access patterns

---

### UC-7: Payload Size Impact

**Goal:** Measure how payload size affects throughput and latency across the same database.

Run three variants with identical concurrency/duration but different payload sizes:

| Variant | payload_size_bytes |
|---------|-------------------|
| Small   | 64                |
| Medium  | 1024              |
| Large   | 8192              |

**What to observe:**
- Latency increase per payload size step
- Throughput degradation curve
- Network vs. disk bottleneck identification

---

### UC-8: Warmup Validation

**Goal:** Verify that warmup phase properly isolates steady-state metrics from cold-start effects.

```yaml
name: "warmup-validation"
adapter: "postgres"
connection_string: "postgres://bench:bench@localhost:5432/benchdb?sslmode=disable"
concurrency: 50
duration_sec: 30
read_write_ratio: 0.8
seed_records: 50000
warmup_sec: 0              # Run 1: no warmup
payload_size_bytes: 256
```

Run twice: once with `warmup_sec: 0`, once with `warmup_sec: 10`. Compare the p99 latencies. The warmed-up run should show lower and more stable p99 due to connection pool priming and OS page cache warming.

---

### UC-9: Engine Overhead Measurement (MockAdapter Baseline)

**Goal:** Measure the engine's own overhead to ensure it isn't the bottleneck.

```yaml
name: "engine-overhead"
adapter: "mock"
mock_read_delay_us: 0      # Zero delay = pure engine overhead
mock_write_delay_us: 0
concurrency: 10000
duration_sec: 10
read_write_ratio: 0.5
seed_records: 0
warmup_sec: 0
```

**What to observe:**
- Measured latency with zero adapter delay = engine overhead
- This should be well under 100 microseconds
- If p99 > 1ms with zero delay, the engine has a bottleneck (channel contention, GC, scheduling)
- Throughput should be in millions of ops/sec range

---

## 3. Regression Testing Workflow

Use the comparison report to detect regressions across code changes or configuration changes:

1. **Establish baseline:** Run UC-3 (balanced workload), save as `baseline.json`
2. **Make change** (code change, config tuning, DB version upgrade, etc.)
3. **Run candidate:** Same UC-3 workload, save as `candidate.json`
4. **Compare:** `./gobench compare --baseline baseline.json --candidate candidate.json`
5. **Evaluate:** Report flags regressions (>5% degradation in p99 or throughput)

### Regression Thresholds

| Metric | Warning | Critical |
|--------|---------|----------|
| p99 latency increase | > 10% | > 25% |
| p50 latency increase | > 15% | > 30% |
| Throughput decrease | > 5% | > 15% |
| Error rate increase | > 0% | > 1% |
