package report_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rajathnavadapr/query-hammer/internal/metrics"
	"github.com/rajathnavadapr/query-hammer/internal/report"
)

// writeFixture serialises a BenchmarkSummary to a temp file and returns the path.
func writeFixture(t *testing.T, s metrics.BenchmarkSummary) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	f := filepath.Join(t.TempDir(), s.RunID+".json")
	if err := os.WriteFile(f, data, 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return f
}

func baselineFixture() metrics.BenchmarkSummary {
	return metrics.BenchmarkSummary{
		RunID:       "mock_baseline_20260101T000000_aaaa",
		Database:    "mock",
		Concurrency: 10,
		DurationSec: 30,
		TotalOps:    30000,
		Throughput:  1000.0,
		Errors:      0,
		ReadStats: metrics.OperationStats{
			Count:  21000,
			Errors: 0,
			Percentiles: map[string]float64{
				"min": 1.0, "p50": 5.0, "p90": 10.0,
				"p95": 12.0, "p99": 20.0, "max": 50.0,
			},
		},
		WriteStats: metrics.OperationStats{
			Count:  9000,
			Errors: 0,
			Percentiles: map[string]float64{
				"min": 2.0, "p50": 8.0, "p90": 15.0,
				"p95": 18.0, "p99": 30.0, "max": 80.0,
			},
		},
	}
}

func candidateFixture() metrics.BenchmarkSummary {
	return metrics.BenchmarkSummary{
		RunID:       "mock_candidate_20260101T000001_bbbb",
		Database:    "mock",
		Concurrency: 10,
		DurationSec: 30,
		TotalOps:    33000, // 10% more ops
		Throughput:  1100.0,
		Errors:      0,
		ReadStats: metrics.OperationStats{
			Count:  23100,
			Errors: 0,
			Percentiles: map[string]float64{
				"min": 0.9, "p50": 4.5, "p90": 9.0,
				"p95": 11.0, "p99": 18.0, "max": 45.0,
			},
		},
		WriteStats: metrics.OperationStats{
			Count:  9900,
			Errors: 0,
			Percentiles: map[string]float64{
				"min": 1.8, "p50": 7.5, "p90": 14.0,
				"p95": 17.0, "p99": 28.0, "max": 75.0,
			},
		},
	}
}

// TestCompareRuns_ThroughputImprovement checks that higher candidate throughput
// is flagged as an improvement (IsRegression == false).
func TestCompareRuns_ThroughputImprovement(t *testing.T) {
	baseFile := writeFixture(t, baselineFixture())
	candFile := writeFixture(t, candidateFixture())

	data, err := report.CompareRuns(baseFile, candFile)
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}

	if data.Throughput.IsRegression {
		t.Error("throughput improved but IsRegression = true")
	}
	if data.Throughput.PctChange <= 0 {
		t.Errorf("expected positive pct change, got %.2f", data.Throughput.PctChange)
	}
}

// TestCompareRuns_LatencyImprovement checks that lower candidate latency is
// flagged as an improvement (IsRegression == false).
func TestCompareRuns_LatencyImprovement(t *testing.T) {
	baseFile := writeFixture(t, baselineFixture())
	candFile := writeFixture(t, candidateFixture())

	data, err := report.CompareRuns(baseFile, candFile)
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}

	if data.Read.P99.IsRegression {
		t.Error("read p99 improved but IsRegression = true")
	}
	if data.Write.P99.IsRegression {
		t.Error("write p99 improved but IsRegression = true")
	}
}

// TestCompareRuns_LatencyRegression checks that higher candidate latency is
// flagged as a regression (IsRegression == true).
func TestCompareRuns_LatencyRegression(t *testing.T) {
	base := baselineFixture()
	// Make candidate strictly worse latency
	cand := baselineFixture()
	cand.RunID = "mock_candidate_20260101T000001_cccc"
	cand.ReadStats.Percentiles["p99"] = 40.0 // double the baseline

	baseFile := writeFixture(t, base)
	candFile := writeFixture(t, cand)

	data, err := report.CompareRuns(baseFile, candFile)
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}

	if !data.Read.P99.IsRegression {
		t.Error("read p99 regressed but IsRegression = false")
	}
}

// TestCompareRuns_DeltaAccuracy verifies that AbsDiff and PctChange are
// computed correctly against known values.
func TestCompareRuns_DeltaAccuracy(t *testing.T) {
	base := baselineFixture() // throughput = 1000
	cand := candidateFixture() // throughput = 1100

	baseFile := writeFixture(t, base)
	candFile := writeFixture(t, cand)

	data, err := report.CompareRuns(baseFile, candFile)
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}

	wantAbsDiff := 100.0
	wantPct := 10.0

	if math.Abs(data.Throughput.AbsDiff-wantAbsDiff) > 0.01 {
		t.Errorf("throughput AbsDiff: got %.2f, want %.2f", data.Throughput.AbsDiff, wantAbsDiff)
	}
	if math.Abs(data.Throughput.PctChange-wantPct) > 0.01 {
		t.Errorf("throughput PctChange: got %.2f, want %.2f", data.Throughput.PctChange, wantPct)
	}
}

// TestCompareRuns_IDs verifies that baseline and candidate IDs are preserved.
func TestCompareRuns_IDs(t *testing.T) {
	base := baselineFixture()
	cand := candidateFixture()

	data, err := report.CompareRuns(writeFixture(t, base), writeFixture(t, cand))
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}

	if data.BaselineID != base.RunID {
		t.Errorf("BaselineID: got %q, want %q", data.BaselineID, base.RunID)
	}
	if data.CandidateID != cand.RunID {
		t.Errorf("CandidateID: got %q, want %q", data.CandidateID, cand.RunID)
	}
}

// TestWriteHTML_ProducesValidFile verifies that WriteHTML creates a non-empty
// file that contains the expected run IDs and Chart.js script tag.
func TestWriteHTML_ProducesValidFile(t *testing.T) {
	base := baselineFixture()
	cand := candidateFixture()

	data, err := report.CompareRuns(writeFixture(t, base), writeFixture(t, cand))
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}

	outPath := filepath.Join(t.TempDir(), "comparison_report.html")
	if err := report.WriteHTML(data, outPath); err != nil {
		t.Fatalf("WriteHTML: %v", err)
	}

	content, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("reading output: %v", err)
	}
	if len(content) == 0 {
		t.Fatal("output file is empty")
	}

	html := string(content)
	for _, want := range []string{
		base.RunID,
		cand.RunID,
		"chart.js",
		"<canvas id=\"readChart\">",
		"<canvas id=\"writeChart\">",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("output HTML missing expected string: %q", want)
		}
	}
}
