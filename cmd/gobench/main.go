// Command gobench is the CLI entrypoint for the GoBench database benchmarking tool.
//
// Usage:
//
//	gobench run     --config <workload.yaml> [--adapter <name>] [--output-dir <dir>]
//	gobench compare --baseline <run1.json> --candidate <run2.json> [--output <report.html>]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/rajathnavadapr/query-hammer/internal/adapter"
	"github.com/rajathnavadapr/query-hammer/internal/config"
	"github.com/rajathnavadapr/query-hammer/internal/engine"
	"github.com/rajathnavadapr/query-hammer/internal/metrics"
	"github.com/rajathnavadapr/query-hammer/internal/report"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "run":
		if err := runCmd(os.Args[2:]); err != nil {
			if !errors.Is(err, flag.ErrHelp) {
				slog.Error("run failed", "error", err)
			}
			os.Exit(1)
		}
	case "compare":
		if err := compareCmd(os.Args[2:]); err != nil {
			if !errors.Is(err, flag.ErrHelp) {
				slog.Error("compare failed", "error", err)
			}
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

// runCmd parses flags for the "run" subcommand and executes a full benchmark.
func runCmd(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	configPath := fs.String("config", "", "path to workload config file (YAML or JSON) [required]")
	adapterName := fs.String("adapter", "", "override the adapter specified in the config file")
	outputDir := fs.String("output-dir", "./results", "directory for JSON result output")
	logLevel := fs.String("log-level", "info", "log verbosity: debug, info, warn, error")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *configPath == "" {
		fs.Usage()
		return fmt.Errorf("--config is required")
	}

	setupLogger(*logLevel)

	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if *adapterName != "" {
		cfg.Adapter = *adapterName
	}

	return executePipeline(cfg, *outputDir)
}

// setupLogger configures the global slog logger with the requested level,
// outputting human-readable text to stderr.
func setupLogger(level string) {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	h := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl})
	slog.SetDefault(slog.New(h))
}

// executePipeline runs the full benchmark pipeline for the given config and
// writes the result JSON to outputDir. It is separated from flag parsing so
// it can be called directly in tests.
func executePipeline(cfg *config.WorkloadConfig, outputDir string) error {
	a, err := adapter.NewAdapter(cfg.Adapter)
	if err != nil {
		return fmt.Errorf("resolving adapter %q: %w", cfg.Adapter, err)
	}

	runID := metrics.GenerateRunID(cfg.Adapter, cfg.Name)

	slog.Info("starting benchmark",
		"run_id", runID,
		"adapter", cfg.Adapter,
		"concurrency", cfg.Concurrency,
		"duration", cfg.Duration,
		"warmup", cfg.WarmupDuration,
		"record_count", cfg.RecordCount,
	)

	r := engine.NewRunner(a, *cfg)
	c := metrics.NewCollector()

	// Start the collector goroutine before Run() so the channel is never full.
	collectDone := make(chan struct{})
	go func() {
		defer close(collectDone)
		c.Collect(r.ResultsChan())
	}()

	// Live progress reporter: prints ops/sec to stderr every second while the
	// steady-state phase is running. It exits when the runner finishes.
	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		var prev int64
		for {
			select {
			case <-collectDone:
				return
			case t := <-ticker.C:
				cur := c.LiveOps()
				rate := cur - prev
				prev = cur
				fmt.Fprintf(os.Stderr, "\r[gobench] %s  ops/s=%-7d  total_ops=%-8d",
					t.Format("15:04:05"), rate, cur)
			}
		}
	}()

	if err := r.Run(context.Background()); err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("run ended with error", "error", err)
	}

	// Wait for the collector to drain and progress reporter to flush.
	<-collectDone
	<-progressDone
	fmt.Fprintln(os.Stderr) // newline after the progress line

	summary := c.Summary(runID, cfg.Adapter, cfg.Concurrency, cfg.Duration)

	outPath, err := report.WriteJSON(summary, outputDir)
	if err != nil {
		return fmt.Errorf("writing report: %w", err)
	}

	slog.Info("benchmark complete",
		"total_ops", summary.TotalOps,
		"throughput_ops_s", fmt.Sprintf("%.1f", summary.Throughput),
		"errors", summary.Errors,
	)
	slog.Info("read latency",
		"p50_ms", fmt.Sprintf("%.2f", summary.ReadStats.Percentiles["p50"]),
		"p99_ms", fmt.Sprintf("%.2f", summary.ReadStats.Percentiles["p99"]),
	)
	slog.Info("write latency",
		"p50_ms", fmt.Sprintf("%.2f", summary.WriteStats.Percentiles["p50"]),
		"p99_ms", fmt.Sprintf("%.2f", summary.WriteStats.Percentiles["p99"]),
	)
	slog.Info("report written", "path", outPath)

	return nil
}

// compareCmd parses flags for the "compare" subcommand and produces an HTML report.
func compareCmd(args []string) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	baseline := fs.String("baseline", "", "path to baseline JSON result [required]")
	candidate := fs.String("candidate", "", "path to candidate JSON result [required]")
	output := fs.String("output", "comparison_report.html", "path for the HTML comparison report")
	logLevel := fs.String("log-level", "info", "log verbosity: debug, info, warn, error")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *baseline == "" || *candidate == "" {
		fs.Usage()
		return fmt.Errorf("--baseline and --candidate are both required")
	}

	setupLogger(*logLevel)

	data, err := report.CompareRuns(*baseline, *candidate)
	if err != nil {
		return fmt.Errorf("comparing runs: %w", err)
	}

	if err := report.WriteHTML(data, *output); err != nil {
		return fmt.Errorf("writing HTML report: %w", err)
	}

	slog.Info("comparison report written", "path", *output)
	slog.Info("throughput delta",
		"baseline_ops_s", fmt.Sprintf("%.1f", data.Throughput.Baseline),
		"candidate_ops_s", fmt.Sprintf("%.1f", data.Throughput.Candidate),
		"pct_change", fmt.Sprintf("%.1f%%", data.Throughput.PctChange),
		"regression", data.Throughput.IsRegression,
	)
	slog.Info("read p99 delta",
		"baseline_ms", fmt.Sprintf("%.2f", data.Read.P99.Baseline),
		"candidate_ms", fmt.Sprintf("%.2f", data.Read.P99.Candidate),
		"pct_change", fmt.Sprintf("%.1f%%", data.Read.P99.PctChange),
		"regression", data.Read.P99.IsRegression,
	)
	slog.Info("write p99 delta",
		"baseline_ms", fmt.Sprintf("%.2f", data.Write.P99.Baseline),
		"candidate_ms", fmt.Sprintf("%.2f", data.Write.P99.Candidate),
		"pct_change", fmt.Sprintf("%.1f%%", data.Write.P99.PctChange),
		"regression", data.Write.P99.IsRegression,
	)
	return nil
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `GoBench - extensible database benchmarking tool

Usage:
  gobench <subcommand> [flags]

Subcommands:
  run      Execute a benchmark workload
  compare  Compare two benchmark result files and generate an HTML report

Run 'gobench <subcommand> --help' for subcommand-specific flags.
`)
}
