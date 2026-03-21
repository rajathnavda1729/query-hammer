package report

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/rajathnavadapr/query-hammer/internal/metrics"
)

// MetricDelta captures the before/after values for a single numeric metric
// along with the computed absolute difference, percentage change, and a flag
// indicating whether the change is a regression.
type MetricDelta struct {
	Baseline     float64 `json:"baseline"`
	Candidate    float64 `json:"candidate"`
	AbsDiff      float64 `json:"abs_diff"`
	PctChange    float64 `json:"pct_change"` // positive = candidate is higher
	IsRegression bool    `json:"is_regression"`
}

// LatencyDeltas holds per-percentile MetricDelta values for one operation class.
type LatencyDeltas struct {
	Min MetricDelta `json:"min"`
	P50 MetricDelta `json:"p50"`
	P90 MetricDelta `json:"p90"`
	P95 MetricDelta `json:"p95"`
	P99 MetricDelta `json:"p99"`
	Max MetricDelta `json:"max"`
}

// ComparisonData is the fully computed diff between two benchmark runs. It is
// passed to the HTML template and can optionally be serialised directly.
type ComparisonData struct {
	BaselineID  string    `json:"baseline_id"`
	CandidateID string    `json:"candidate_id"`
	BaselineDB  string    `json:"baseline_db"`
	CandidateDB string    `json:"candidate_db"`
	GeneratedAt time.Time `json:"generated_at"`

	Throughput MetricDelta `json:"throughput"`
	TotalOps   MetricDelta `json:"total_ops"`
	ErrorRate  MetricDelta `json:"error_rate"` // errors / total_ops * 100

	Read  LatencyDeltas `json:"read_latency"`
	Write LatencyDeltas `json:"write_latency"`
}

// CompareRuns loads two BenchmarkSummary JSON files and returns a fully
// populated ComparisonData. fileA is the baseline, fileB is the candidate.
func CompareRuns(baselinePath, candidatePath string) (ComparisonData, error) {
	baseline, err := loadSummary(baselinePath)
	if err != nil {
		return ComparisonData{}, fmt.Errorf("compare: loading baseline %q: %w", baselinePath, err)
	}
	candidate, err := loadSummary(candidatePath)
	if err != nil {
		return ComparisonData{}, fmt.Errorf("compare: loading candidate %q: %w", candidatePath, err)
	}

	baselineErrRate := errorRate(baseline)
	candidateErrRate := errorRate(candidate)

	data := ComparisonData{
		BaselineID:  baseline.RunID,
		CandidateID: candidate.RunID,
		BaselineDB:  baseline.Database,
		CandidateDB: candidate.Database,
		GeneratedAt: time.Now().UTC(),

		// Higher throughput = improvement; lower = regression.
		Throughput: throughputDelta(baseline.Throughput, candidate.Throughput),
		TotalOps:   throughputDelta(float64(baseline.TotalOps), float64(candidate.TotalOps)),

		// Higher error rate = regression.
		ErrorRate: latencyDelta(baselineErrRate, candidateErrRate),

		Read:  buildLatencyDeltas(baseline.ReadStats.Percentiles, candidate.ReadStats.Percentiles),
		Write: buildLatencyDeltas(baseline.WriteStats.Percentiles, candidate.WriteStats.Percentiles),
	}

	return data, nil
}

// loadSummary reads and deserialises a BenchmarkSummary from a JSON file.
func loadSummary(path string) (metrics.BenchmarkSummary, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return metrics.BenchmarkSummary{}, fmt.Errorf("reading %q: %w", path, err)
	}
	var s metrics.BenchmarkSummary
	if err := json.Unmarshal(data, &s); err != nil {
		return metrics.BenchmarkSummary{}, fmt.Errorf("parsing %q: %w", path, err)
	}
	return s, nil
}

// errorRate returns errors / totalOps * 100, or 0 if no ops were recorded.
func errorRate(s metrics.BenchmarkSummary) float64 {
	if s.TotalOps == 0 {
		return 0
	}
	return float64(s.Errors) / float64(s.TotalOps) * 100
}

// latencyDelta builds a MetricDelta where a higher candidate value is a regression
// (used for latencies and error rates).
func latencyDelta(baseline, candidate float64) MetricDelta {
	abs := candidate - baseline
	pct := pctChange(baseline, candidate)
	return MetricDelta{
		Baseline:     round2(baseline),
		Candidate:    round2(candidate),
		AbsDiff:      round2(abs),
		PctChange:    round2(pct),
		IsRegression: candidate > baseline,
	}
}

// throughputDelta builds a MetricDelta where a lower candidate value is a regression
// (used for throughput / total ops).
func throughputDelta(baseline, candidate float64) MetricDelta {
	abs := candidate - baseline
	pct := pctChange(baseline, candidate)
	return MetricDelta{
		Baseline:     round2(baseline),
		Candidate:    round2(candidate),
		AbsDiff:      round2(abs),
		PctChange:    round2(pct),
		IsRegression: candidate < baseline,
	}
}

// buildLatencyDeltas constructs a LatencyDeltas by pairing corresponding
// percentile values from the baseline and candidate maps.
func buildLatencyDeltas(base, cand map[string]float64) LatencyDeltas {
	d := func(key string) MetricDelta {
		return latencyDelta(base[key], cand[key])
	}
	return LatencyDeltas{
		Min: d("min"),
		P50: d("p50"),
		P90: d("p90"),
		P95: d("p95"),
		P99: d("p99"),
		Max: d("max"),
	}
}

func pctChange(baseline, candidate float64) float64 {
	if baseline == 0 {
		if candidate == 0 {
			return 0
		}
		return math.Inf(1)
	}
	return (candidate - baseline) / math.Abs(baseline) * 100
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
