package report

import (
	"embed"
	"fmt"
	"html/template"
	"os"
)

//go:embed templates/report.html
var templateFS embed.FS

// latencyRow is a single row in the percentile table rendered by the template.
type latencyRow struct {
	MetricDelta
}

// WriteHTML renders the comparison template with data and writes the result to
// outputPath, creating any missing parent directories.
func WriteHTML(data ComparisonData, outputPath string) error {
	tmplBytes, err := templateFS.ReadFile("templates/report.html")
	if err != nil {
		return fmt.Errorf("report: reading embedded template: %w", err)
	}

	// Register a template function that converts LatencyDeltas into an ordered
	// slice of (label, MetricDelta) pairs for the percentile tables.
	funcMap := template.FuncMap{
		"latencyRows": func(ld LatencyDeltas) []struct {
			Label string
			MetricDelta
		} {
			return []struct {
				Label string
				MetricDelta
			}{
				{"min", ld.Min},
				{"p50", ld.P50},
				{"p90", ld.P90},
				{"p95", ld.P95},
				{"p99", ld.P99},
				{"max", ld.Max},
			}
		},
	}

	tmpl, err := template.New("report").Funcs(funcMap).Parse(string(tmplBytes))
	if err != nil {
		return fmt.Errorf("report: parsing HTML template: %w", err)
	}

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("report: creating %q: %w", outputPath, err)
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("report: executing template: %w", err)
	}
	return nil
}
