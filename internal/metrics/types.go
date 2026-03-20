// Package metrics defines the data types shared between the execution engine,
// the collector goroutine, and the report layer.
package metrics

import "time"

// OpType identifies whether an operation was a read or a write.
type OpType string

const (
	OpRead  OpType = "READ"
	OpWrite OpType = "WRITE"
)

// OperationResult is sent by each worker to the central collector channel
// after every completed (or failed) database operation.
type OperationResult struct {
	OpType   OpType
	Latency  time.Duration
	HasError bool
}

// OperationStats holds the aggregated statistics for a single operation class
// (read or write) extracted from an HDR Histogram after the run completes.
type OperationStats struct {
	Count       int64              `json:"count"`
	Errors      int64              `json:"errors"`
	Percentiles map[string]float64 `json:"latency_percentiles_ms"`
}

// BenchmarkSummary is the top-level result produced by a single benchmark run.
// It is serialised to JSON as the primary output artifact.
type BenchmarkSummary struct {
	RunID       string         `json:"run_id"`
	Database    string         `json:"database"`
	Concurrency int            `json:"concurrency"`
	DurationSec float64        `json:"duration_sec"`
	TotalOps    int64          `json:"total_ops"`
	Throughput  float64        `json:"throughput_ops"`
	Errors      int64          `json:"errors"`
	ReadStats   OperationStats `json:"read_stats"`
	WriteStats  OperationStats `json:"write_stats"`
}
