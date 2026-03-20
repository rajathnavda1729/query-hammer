package report_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rajathnavadapr/query-hammer/internal/metrics"
	"github.com/rajathnavadapr/query-hammer/internal/report"
)

func sampleSummary() metrics.BenchmarkSummary {
	return metrics.BenchmarkSummary{
		RunID:       "mock_test-workload_20260321T000000_abcd",
		Database:    "mock",
		Concurrency: 10,
		DurationSec: 5.0,
		TotalOps:    1000,
		Throughput:  200.0,
		Errors:      5,
		ReadStats: metrics.OperationStats{
			Count:  700,
			Errors: 3,
			Percentiles: map[string]float64{
				"min": 1.0, "p50": 5.0, "p90": 9.0,
				"p95": 9.5, "p99": 9.9, "max": 10.0,
			},
		},
		WriteStats: metrics.OperationStats{
			Count:  300,
			Errors: 2,
			Percentiles: map[string]float64{
				"min": 5.0, "p50": 15.0, "p90": 25.0,
				"p95": 27.5, "p99": 29.0, "max": 30.0,
			},
		},
	}
}

// TestWriteJSON_RoundTrip verifies that a BenchmarkSummary serialised by
// WriteJSON can be deserialised back into an identical struct.
func TestWriteJSON_RoundTrip(t *testing.T) {
	t.Parallel()

	original := sampleSummary()
	path, err := report.WriteJSON(original, t.TempDir())
	if err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}

	var got metrics.BenchmarkSummary
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshalling output: %v", err)
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"RunID", got.RunID, original.RunID},
		{"Database", got.Database, original.Database},
		{"Concurrency", got.Concurrency, original.Concurrency},
		{"TotalOps", got.TotalOps, original.TotalOps},
		{"Errors", got.Errors, original.Errors},
		{"Throughput", got.Throughput, original.Throughput},
		{"ReadStats.Count", got.ReadStats.Count, original.ReadStats.Count},
		{"ReadStats.Errors", got.ReadStats.Errors, original.ReadStats.Errors},
		{"WriteStats.Count", got.WriteStats.Count, original.WriteStats.Count},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}

	// Spot-check a percentile survives the round-trip.
	if got.ReadStats.Percentiles["p99"] != original.ReadStats.Percentiles["p99"] {
		t.Errorf("ReadStats.p99: got %v, want %v",
			got.ReadStats.Percentiles["p99"], original.ReadStats.Percentiles["p99"])
	}
}

// TestWriteJSON_FileNameMatchesRunID verifies the output file is named
// <run_id>.json inside the requested output directory.
func TestWriteJSON_FileNameMatchesRunID(t *testing.T) {
	t.Parallel()

	s := sampleSummary()
	dir := t.TempDir()
	path, err := report.WriteJSON(s, dir)
	if err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	want := filepath.Join(dir, s.RunID+".json")
	if path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("stat %q: %v", path, err)
	}
}

// TestWriteJSON_CreatesNestedOutputDir verifies that WriteJSON creates any
// missing intermediate directories in the output path.
func TestWriteJSON_CreatesNestedOutputDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "a", "b", "c")
	s := metrics.BenchmarkSummary{RunID: "test_run_20260321T000000_0000"}

	if _, err := report.WriteJSON(s, dir); err != nil {
		t.Fatalf("WriteJSON with nested dir: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("output dir not created: %v", err)
	}
}

// TestWriteJSON_OutputIsValidJSON verifies the written file contains
// syntactically valid JSON with the top-level run_id key present.
func TestWriteJSON_OutputIsValidJSON(t *testing.T) {
	t.Parallel()

	path, err := report.WriteJSON(sampleSummary(), t.TempDir())
	if err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading file: %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if _, ok := raw["run_id"]; !ok {
		t.Errorf("output JSON missing 'run_id' key; keys present: %v", keys(raw))
	}
	if _, ok := raw["read_stats"]; !ok {
		t.Errorf("output JSON missing 'read_stats' key")
	}
	if _, ok := raw["write_stats"]; !ok {
		t.Errorf("output JSON missing 'write_stats' key")
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
