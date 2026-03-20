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
	"os"

	// Import internal/adapter so all adapter init() functions run, registering
	// every backend (mock, and real DBs added in later phases) in the factory.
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
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
			}
			os.Exit(1)
		}
	case "compare":
		if err := compareCmd(os.Args[2:]); err != nil {
			if !errors.Is(err, flag.ErrHelp) {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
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

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *configPath == "" {
		fs.Usage()
		return fmt.Errorf("--config is required")
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if *adapterName != "" {
		cfg.Adapter = *adapterName
	}

	return executePipeline(cfg, *outputDir)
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
	fmt.Printf("[gobench] run_id=%s  adapter=%s  concurrency=%d  duration=%s\n",
		runID, cfg.Adapter, cfg.Concurrency, cfg.Duration)

	r := engine.NewRunner(a, *cfg)
	c := metrics.NewCollector()

	// Start the collector goroutine before Run() so the channel is never full.
	collectDone := make(chan struct{})
	go func() {
		defer close(collectDone)
		c.Collect(r.ResultsChan())
	}()

	if err := r.Run(context.Background()); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "warning: run ended with error: %v\n", err)
	}

	// Wait for the collector to drain any results buffered in the channel.
	<-collectDone

	summary := c.Summary(runID, cfg.Adapter, cfg.Concurrency, cfg.Duration)

	outPath, err := report.WriteJSON(summary, outputDir)
	if err != nil {
		return fmt.Errorf("writing report: %w", err)
	}

	fmt.Printf("[gobench] total_ops=%-8d  throughput=%.1f ops/s  errors=%d\n",
		summary.TotalOps, summary.Throughput, summary.Errors)
	fmt.Printf("[gobench] read  p50=%.2fms  p99=%.2fms\n",
		summary.ReadStats.Percentiles["p50"], summary.ReadStats.Percentiles["p99"])
	fmt.Printf("[gobench] write p50=%.2fms  p99=%.2fms\n",
		summary.WriteStats.Percentiles["p50"], summary.WriteStats.Percentiles["p99"])
	fmt.Printf("[gobench] report → %s\n", outPath)
	return nil
}

// compareCmd parses flags for the "compare" subcommand and produces an HTML report.
func compareCmd(args []string) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	baseline := fs.String("baseline", "", "path to baseline JSON result [required]")
	candidate := fs.String("candidate", "", "path to candidate JSON result [required]")
	output := fs.String("output", "comparison_report.html", "path for the HTML comparison report")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *baseline == "" || *candidate == "" {
		fs.Usage()
		return fmt.Errorf("--baseline and --candidate are both required")
	}

	// TODO(Phase 7): wire compare logic and HTML report generation.
	fmt.Printf("compare: baseline=%s candidate=%s output=%s\n", *baseline, *candidate, *output)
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
