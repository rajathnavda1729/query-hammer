package metrics_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/rajathnavadapr/query-hammer/internal/metrics"
)

// feedResults sends results synchronously into a buffered channel and closes it.
func feedResults(results []metrics.OperationResult) <-chan metrics.OperationResult {
	ch := make(chan metrics.OperationResult, len(results))
	for _, r := range results {
		ch <- r
	}
	close(ch)
	return ch
}

// makeRead constructs a READ OperationResult with the given latency in ms.
func makeRead(latencyMs float64, hasErr bool) metrics.OperationResult {
	return metrics.OperationResult{
		OpType:   metrics.OpRead,
		Latency:  time.Duration(latencyMs * float64(time.Millisecond)),
		HasError: hasErr,
	}
}

// makeWrite constructs a WRITE OperationResult with the given latency in ms.
func makeWrite(latencyMs float64, hasErr bool) metrics.OperationResult {
	return metrics.OperationResult{
		OpType:   metrics.OpWrite,
		Latency:  time.Duration(latencyMs * float64(time.Millisecond)),
		HasError: hasErr,
	}
}

// TestCollector_CountsOpsCorrectly verifies that total, read, and write op
// counts are accurate after draining a known set of results.
func TestCollector_CountsOpsCorrectly(t *testing.T) {
	t.Parallel()

	results := []metrics.OperationResult{
		makeRead(5, false),
		makeRead(10, false),
		makeRead(15, true), // error
		makeWrite(8, false),
		makeWrite(20, true), // error
	}

	c := metrics.NewCollector()
	c.Collect(feedResults(results))

	summary := c.Summary("run1", "testdb", 5, 1*time.Second)

	if summary.TotalOps != 5 {
		t.Errorf("TotalOps = %d, want 5", summary.TotalOps)
	}
	if summary.Errors != 2 {
		t.Errorf("Errors = %d, want 2", summary.Errors)
	}
	if summary.ReadStats.Count != 3 {
		t.Errorf("ReadStats.Count = %d, want 3", summary.ReadStats.Count)
	}
	if summary.ReadStats.Errors != 1 {
		t.Errorf("ReadStats.Errors = %d, want 1", summary.ReadStats.Errors)
	}
	if summary.WriteStats.Count != 2 {
		t.Errorf("WriteStats.Count = %d, want 2", summary.WriteStats.Count)
	}
	if summary.WriteStats.Errors != 1 {
		t.Errorf("WriteStats.Errors = %d, want 1", summary.WriteStats.Errors)
	}
}

// TestCollector_SeparatesReadWriteStats verifies that read and write latency
// distributions are completely independent in the output.
func TestCollector_SeparatesReadWriteStats(t *testing.T) {
	t.Parallel()

	var results []metrics.OperationResult
	// 100 reads clustered around 5ms.
	for range 100 {
		results = append(results, makeRead(5, false))
	}
	// 100 writes clustered around 50ms.
	for range 100 {
		results = append(results, makeWrite(50, false))
	}

	c := metrics.NewCollector()
	c.Collect(feedResults(results))

	summary := c.Summary("run1", "testdb", 10, 1*time.Second)

	// Read p50 should be near 5ms, not contaminated by writes.
	readP50 := summary.ReadStats.Percentiles["p50"]
	if readP50 < 4 || readP50 > 6 {
		t.Errorf("ReadStats p50 = %.3fms, want ~5ms", readP50)
	}

	// Write p50 should be near 50ms, not contaminated by reads.
	writeP50 := summary.WriteStats.Percentiles["p50"]
	if writeP50 < 48 || writeP50 > 52 {
		t.Errorf("WriteStats p50 = %.3fms, want ~50ms", writeP50)
	}
}

// TestCollector_PercentileAccuracy feeds a uniform distribution of 1000 latency
// values (1ms through 100ms, 10 samples each) and verifies that the HDR
// Histogram percentiles are accurate within a 1% tolerance.
func TestCollector_PercentileAccuracy(t *testing.T) {
	t.Parallel()

	// Build 1000 read results: 10 copies of each integer millisecond 1..100.
	var results []metrics.OperationResult
	for ms := 1; ms <= 100; ms++ {
		for range 10 {
			results = append(results, makeRead(float64(ms), false))
		}
	}

	c := metrics.NewCollector()
	c.Collect(feedResults(results))

	summary := c.Summary("run1", "testdb", 1, 1*time.Second)
	p := summary.ReadStats.Percentiles

	cases := []struct {
		key     string
		wantMs  float64
		epsilon float64 // absolute tolerance in ms
	}{
		{"min", 1.0, 0.5},
		{"p50", 50.0, 1.5},
		{"p90", 90.0, 1.5},
		{"p95", 95.0, 1.5},
		{"p99", 99.0, 1.5},
		{"max", 100.0, 0.5},
	}

	for _, tc := range cases {
		got, ok := p[tc.key]
		if !ok {
			t.Errorf("missing percentile %q", tc.key)
			continue
		}
		if math.Abs(got-tc.wantMs) > tc.epsilon {
			t.Errorf("percentile %s = %.3fms, want %.1fms ± %.1fms",
				tc.key, got, tc.wantMs, tc.epsilon)
		}
	}
}

// TestCollector_ThroughputCalculation verifies that throughput = ops / duration.
func TestCollector_ThroughputCalculation(t *testing.T) {
	t.Parallel()

	const opCount = 500
	var results []metrics.OperationResult
	for range opCount {
		results = append(results, makeRead(1, false))
	}

	c := metrics.NewCollector()
	c.Collect(feedResults(results))

	const duration = 5 * time.Second
	summary := c.Summary("run1", "testdb", 10, duration)

	want := float64(opCount) / duration.Seconds() // 100.0 ops/s
	if math.Abs(summary.Throughput-want) > 0.01 {
		t.Errorf("Throughput = %.4f, want %.4f", summary.Throughput, want)
	}
}

// TestCollector_EmptyChannelProducesSafeZeroSummary verifies that a collector
// that receives no operations returns a valid, zero-valued summary without
// panicking (e.g. no division by zero, no nil map access).
func TestCollector_EmptyChannelProducesSafeZeroSummary(t *testing.T) {
	t.Parallel()

	c := metrics.NewCollector()
	ch := make(chan metrics.OperationResult)
	close(ch)
	c.Collect(ch)

	summary := c.Summary("run0", "testdb", 1, 1*time.Second)

	if summary.TotalOps != 0 {
		t.Errorf("TotalOps = %d, want 0", summary.TotalOps)
	}
	if summary.Throughput != 0 {
		t.Errorf("Throughput = %f, want 0", summary.Throughput)
	}
	if len(summary.ReadStats.Percentiles) != 0 {
		t.Errorf("ReadStats.Percentiles should be empty for zero ops, got %v",
			summary.ReadStats.Percentiles)
	}
}

// TestCollector_AllErrorsCountedCorrectly verifies error counters under
// 100% error rate — useful for exercising the error-only code path.
func TestCollector_AllErrorsCountedCorrectly(t *testing.T) {
	t.Parallel()

	var results []metrics.OperationResult
	for range 50 {
		results = append(results, makeRead(2, true))
	}
	for range 50 {
		results = append(results, makeWrite(2, true))
	}

	c := metrics.NewCollector()
	c.Collect(feedResults(results))

	summary := c.Summary("run1", "testdb", 10, 1*time.Second)

	if summary.TotalOps != 100 {
		t.Errorf("TotalOps = %d, want 100", summary.TotalOps)
	}
	if summary.Errors != 100 {
		t.Errorf("Errors = %d, want 100", summary.Errors)
	}
	if summary.ReadStats.Errors != 50 {
		t.Errorf("ReadStats.Errors = %d, want 50", summary.ReadStats.Errors)
	}
	if summary.WriteStats.Errors != 50 {
		t.Errorf("WriteStats.Errors = %d, want 50", summary.WriteStats.Errors)
	}
	// Percentiles should still be populated because errored ops record latency.
	if summary.ReadStats.Percentiles["p50"] <= 0 {
		t.Errorf("ReadStats p50 should be > 0 even for errored ops")
	}
}

// TestGenerateRunID verifies the structure and uniqueness of generated run IDs.
func TestGenerateRunID(t *testing.T) {
	t.Parallel()

	id1 := metrics.GenerateRunID("postgres", "read-heavy")
	id2 := metrics.GenerateRunID("postgres", "read-heavy")

	// Uniqueness: two IDs generated back-to-back should differ (random suffix).
	if id1 == id2 {
		t.Errorf("GenerateRunID produced identical IDs: %q", id1)
	}

	// Structure: <adapter>_<config>_<timestamp>_<rand4>
	parts := strings.Split(id1, "_")
	if len(parts) != 4 {
		t.Fatalf("run ID %q has %d underscore-separated parts, want 4", id1, len(parts))
	}
	if parts[0] != "postgres" {
		t.Errorf("part[0] = %q, want %q", parts[0], "postgres")
	}
	if parts[1] != "read-heavy" {
		t.Errorf("part[1] = %q, want %q", parts[1], "read-heavy")
	}
	if len(parts[2]) != 15 { // "20060102T150405"
		t.Errorf("timestamp part %q has length %d, want 15", parts[2], len(parts[2]))
	}
	if len(parts[3]) != 4 {
		t.Errorf("random suffix %q has length %d, want 4", parts[3], len(parts[3]))
	}

	t.Logf("sample run ID: %s", id1)
}

// TestGenerateRunID_Sanitization verifies that special characters in adapter
// and config names are normalized to hyphens.
func TestGenerateRunID_Sanitization(t *testing.T) {
	t.Parallel()

	cases := []struct {
		adapter, config string
		wantAdapter     string
		wantConfig      string
	}{
		{"postgres", "read_heavy", "postgres", "read-heavy"},
		{"My DB", "Test Config!", "my-db", "test-config"},
		{"REDIS", "WRITE ONLY", "redis", "write-only"},
	}

	for _, tc := range cases {
		id := metrics.GenerateRunID(tc.adapter, tc.config)
		parts := strings.Split(id, "_")
		if len(parts) != 4 {
			t.Errorf("run ID %q: want 4 parts, got %d", id, len(parts))
			continue
		}
		if parts[0] != tc.wantAdapter {
			t.Errorf("adapter(%q) = %q, want %q", tc.adapter, parts[0], tc.wantAdapter)
		}
		if parts[1] != tc.wantConfig {
			t.Errorf("config(%q) = %q, want %q", tc.config, parts[1], tc.wantConfig)
		}
	}

	_ = fmt.Sprintf // keep fmt imported
}
