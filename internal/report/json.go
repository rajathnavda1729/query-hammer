// Package report handles serialization of benchmark results to JSON and
// generation of HTML comparison reports.
package report

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rajathnavadapr/query-hammer/internal/metrics"
)

// WriteJSON serialises summary to a pretty-printed JSON file at
// <outputDir>/<run_id>.json, creating outputDir if necessary.
// It returns the absolute path of the written file.
func WriteJSON(summary metrics.BenchmarkSummary, outputDir string) (string, error) {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", fmt.Errorf("report: creating output dir %q: %w", outputDir, err)
	}

	outPath := filepath.Join(outputDir, summary.RunID+".json")

	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return "", fmt.Errorf("report: marshalling summary: %w", err)
	}

	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", fmt.Errorf("report: writing %q: %w", outPath, err)
	}

	return outPath, nil
}
