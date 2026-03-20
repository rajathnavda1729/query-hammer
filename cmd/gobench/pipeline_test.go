package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rajathnavadapr/query-hammer/internal/config"
	"github.com/rajathnavadapr/query-hammer/internal/metrics"
)

// shortMockConfig builds a WorkloadConfig suitable for fast E2E tests.
func shortMockConfig(name string, duration, warmup time.Duration) *config.WorkloadConfig {
	return &config.WorkloadConfig{
		Name:             name,
		Adapter:          "mock",
		ConnectionString: "",
		Concurrency:      5,
		Duration:         duration,
		WarmupDuration:   warmup,
		RecordCount:      10,
		ReadRatio:        0.7,
		PayloadSizeBytes: 64,
	}
}

// TestPipeline_MockAdapterProducesValidJSON runs the full benchmark pipeline
// against the mock adapter and verifies the JSON output is well-formed and
// contains all expected top-level fields with sensible values.
func TestPipeline_MockAdapterProducesValidJSON(t *testing.T) {
	cfg := shortMockConfig("e2e-test", 300*time.Millisecond, 0)
	outputDir := t.TempDir()

	if err := executePipeline(cfg, outputDir); err != nil {
		t.Fatalf("executePipeline: %v", err)
	}

	// Locate the output file.
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		t.Fatalf("reading output dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 output file, found %d", len(entries))
	}

	outPath := filepath.Join(outputDir, entries[0].Name())
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}

	var summary metrics.BenchmarkSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}

	// Structural checks.
	if summary.RunID == "" {
		t.Error("RunID is empty")
	}
	if summary.Database != "mock" {
		t.Errorf("Database = %q, want %q", summary.Database, "mock")
	}
	if summary.Concurrency != cfg.Concurrency {
		t.Errorf("Concurrency = %d, want %d", summary.Concurrency, cfg.Concurrency)
	}
	if summary.TotalOps <= 0 {
		t.Errorf("TotalOps = %d, want > 0", summary.TotalOps)
	}
	if summary.Throughput <= 0 {
		t.Errorf("Throughput = %.2f, want > 0", summary.Throughput)
	}

	// Percentile sanity: p99 >= p50 > 0 for ops that completed.
	readP50 := summary.ReadStats.Percentiles["p50"]
	readP99 := summary.ReadStats.Percentiles["p99"]
	if readP50 <= 0 {
		t.Errorf("ReadStats p50 = %.3fms, want > 0", readP50)
	}
	if readP99 < readP50 {
		t.Errorf("ReadStats p99 (%.3fms) < p50 (%.3fms)", readP99, readP50)
	}

	t.Logf("run_id=%s total_ops=%d throughput=%.1f ops/s",
		summary.RunID, summary.TotalOps, summary.Throughput)
	t.Logf("read  p50=%.2fms p99=%.2fms", readP50, readP99)
}

// TestPipeline_WarmupDoesNotContaminateOutputMetrics runs a warmup-enabled
// pipeline and checks that the reported DurationSec reflects only the
// steady-state window.
func TestPipeline_WarmupDoesNotContaminateOutputMetrics(t *testing.T) {
	const steady = 300 * time.Millisecond
	const warmup = 100 * time.Millisecond

	cfg := shortMockConfig("warmup-e2e", steady, warmup)
	outputDir := t.TempDir()

	if err := executePipeline(cfg, outputDir); err != nil {
		t.Fatalf("executePipeline: %v", err)
	}

	entries, _ := os.ReadDir(outputDir)
	data, _ := os.ReadFile(filepath.Join(outputDir, entries[0].Name()))

	var summary metrics.BenchmarkSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}

	// DurationSec should match the configured steady-state duration.
	wantSec := steady.Seconds()
	if summary.DurationSec != wantSec {
		t.Errorf("DurationSec = %v, want %v", summary.DurationSec, wantSec)
	}
	if summary.TotalOps <= 0 {
		t.Errorf("TotalOps = %d after warmup+steady run, want > 0", summary.TotalOps)
	}
}
