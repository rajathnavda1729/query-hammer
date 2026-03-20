# Project Specification: GoBench - Extensible Database Benchmarking Tool

## 1. Project Overview
GoBench is a custom, highly concurrent database benchmarking tool written in Go. Its primary purpose is to test various databases (e.g., PostgreSQL, Redis, ClickHouse) under configurable workloads, capture high-fidelity metrics (p50, p90, p99 latencies), and generate both machine-readable (JSON) and human-readable (HTML) comparative reports.

## 2. Tech Stack
* **Language:** Go (1.21+)
* **Concurrency:** Native Goroutines, Channels, `sync.WaitGroup`, `context`
* **Metrics:** `github.com/HdrHistogram/hdrhistogram-go` (for accurate, low-memory latency percentile calculations)
* **Configuration:** `gopkg.in/yaml.v3` or standard `encoding/json`
* **Reporting:** `html/template` (Standard Library) injected with Chart.js via CDN for HTML reports.
* **Database Drivers:** `github.com/lib/pq` (Postgres), `github.com/redis/go-redis/v9` (Redis), `github.com/ClickHouse/clickhouse-go/v2` (ClickHouse).

## 3. Functional Requirements (FRs)
* **FR1: Pluggable Database Adapters:** The system must use a strict interface allowing new databases to be added without modifying the core execution engine.
* **FR2: Workload Configuration:** Users must be able to define test parameters via a JSON/YAML file (Concurrency level, Duration, Read/Write ratio, payload size).
* **FR3: Execution Phases:** The runner must support:
    * `Init`: Connection setup.
    * `Seed`: Injecting initial mock data.
    * `Warmup`: Running operations without recording metrics.
    * `Steady State`: Active metric recording.
    * `Teardown`: Clean disconnection and data purge.
* **FR4: Metric Collection:** The tool must capture total operations, operations per second (throughput), error rates, and latency percentiles (Min, Max, p50, p90, p95, p99).
* **FR5: Report Generation:** * Output raw metrics to `<run_id>.json`.
    * Provide a CLI command to compare two JSON files and output a `comparison_report.html` containing performance deltas and visual charts.

## 4. Non-Functional Requirements (NFRs)
* **NFR1: High Concurrency / Low Overhead:** The engine itself must not become the bottleneck. It should comfortably handle 10,000+ concurrent workers.
* **NFR2: Lock-Free Metric Aggregation:** Worker threads must not block each other when reporting metrics. Use buffered channels or atomic counters to feed the central metric collector.
* **NFR3: Accurate Timekeeping:** Avoid standard slice appends for millions of latency records to prevent GC pauses. HDR Histogram must be used.
* **NFR4: Clean Architecture:** Strict separation of concerns between `cmd` (CLI), `engine` (Runner), `adapter` (DB logic), and `report` (Output).

## 5. High-Level Design (HLD)
The system is divided into four main decoupled domains:

1.  **Configuration Manager:** Parses CLI flags and workload files.
2.  **Execution Engine (`runner`):** Spawns worker goroutines. It passes a shared `context` for timeout management and holds a reference to the injected `DBAdapter`.
3.  **Database Adapters (`adapter`):** Implementations of the core interface for specific DBs.
4.  **Telemetry & Reporting (`metrics`, `report`):** A dedicated goroutine listens to a `resultsChan`, updating the HDR Histogram and atomic counters. Post-run, the report module formats this data.

## 6. Low-Level Design (LLD)

### 6.1 Core Interfaces
```go
package adapter

import "context"

type DBAdapter interface {
	Init(ctx context.Context, connectionString string) error
	Seed(ctx context.Context, recordCount int) error
	DoRead(ctx context.Context) error
	DoWrite(ctx context.Context) error
	Close() error
}