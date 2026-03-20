// Package engine orchestrates benchmark lifecycle phases and manages the
// worker pool that drives operations against a DBAdapter.
package engine

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/rajathnavadapr/query-hammer/internal/adapter"
	"github.com/rajathnavadapr/query-hammer/internal/config"
	"github.com/rajathnavadapr/query-hammer/internal/metrics"
)

const resultsChanBuffer = 100_000

// Runner orchestrates all benchmark lifecycle phases:
// Init → Seed → Warmup → SteadyState → (resultsChan close).
type Runner struct {
	adapter     adapter.DBAdapter
	cfg         config.WorkloadConfig
	resultsChan chan metrics.OperationResult
}

// NewRunner creates a Runner with the given adapter and workload config.
// The internal results channel is pre-allocated with a 100k-entry buffer.
// Callers must begin draining ResultsChan() (e.g. by starting a Collector)
// before calling Run to avoid backpressure inflating measured latency.
func NewRunner(a adapter.DBAdapter, cfg config.WorkloadConfig) *Runner {
	return &Runner{
		adapter:     a,
		cfg:         cfg,
		resultsChan: make(chan metrics.OperationResult, resultsChanBuffer),
	}
}

// ResultsChan returns the read-only side of the results channel.
// Run closes this channel once all workers have exited, signalling the
// Collector goroutine to drain and produce its final summary.
func (r *Runner) ResultsChan() <-chan metrics.OperationResult {
	return r.resultsChan
}

// Run executes all benchmark phases in order and blocks until completion.
// It installs a SIGINT/SIGTERM handler so Ctrl+C triggers a graceful shutdown
// instead of a hard kill. resultsChan is always closed when Run returns.
//
// Shutdown order (DQ-10):
//  1. Context expires or SIGINT received
//  2. Workers detect ctx.Done(), finish current op, exit
//  3. wg.Wait() blocks until all workers have returned
//  4. resultsChan is closed
//  5. Collector drains remaining items and exits
func (r *Runner) Run(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Always close the channel so the Collector's range loop can exit.
	defer close(r.resultsChan)

	adapterCfg := adapter.AdapterConfig{
		ConnectionString: r.cfg.ConnectionString,
		Concurrency:      r.cfg.Concurrency,
		PayloadSizeBytes: r.cfg.PayloadSizeBytes,
	}

	if err := r.adapter.Init(ctx, adapterCfg); err != nil {
		return fmt.Errorf("engine: init: %w", err)
	}

	if err := r.adapter.Seed(ctx, r.cfg.RecordCount); err != nil {
		return fmt.Errorf("engine: seed: %w", err)
	}

	if r.cfg.WarmupDuration > 0 {
		if err := r.runWarmup(ctx); err != nil {
			return fmt.Errorf("engine: warmup: %w", err)
		}
	}

	r.runSteadyState(ctx)
	return nil
}

// runWarmup runs the full worker pool for WarmupDuration using a throwaway
// channel and context. Results are discarded; the main resultsChan receives
// nothing during warmup, ensuring zero metric contamination (DQ-3).
func (r *Runner) runWarmup(ctx context.Context) error {
	warmupCtx, cancel := context.WithTimeout(ctx, r.cfg.WarmupDuration)
	defer cancel()

	warmupChan := make(chan metrics.OperationResult, resultsChanBuffer)

	// Drain goroutine reads and discards all warmup results.
	go func() {
		for range warmupChan {
		}
	}()

	var wg sync.WaitGroup
	for range r.cfg.Concurrency {
		wg.Add(1)
		go r.runWorker(warmupCtx, warmupChan, &wg)
	}
	wg.Wait()
	close(warmupChan)
	return nil
}

// runSteadyState runs the full worker pool for the configured Duration,
// routing all OperationResults to resultsChan. wg.Wait() blocks until every
// worker has exited; the caller's deferred close(resultsChan) then fires.
func (r *Runner) runSteadyState(ctx context.Context) {
	steadyCtx, cancel := context.WithTimeout(ctx, r.cfg.Duration)
	defer cancel()

	var wg sync.WaitGroup
	for range r.cfg.Concurrency {
		wg.Add(1)
		go r.runWorker(steadyCtx, r.resultsChan, &wg)
	}
	wg.Wait()
}

// runWorker executes read/write operations in a tight loop until the context
// is cancelled. Each completed operation (success or error) produces one
// OperationResult sent to ch. If ch is full, the worker blocks, providing
// natural backpressure back to the engine (DQ-2).
func (r *Runner) runWorker(ctx context.Context, ch chan<- metrics.OperationResult, wg *sync.WaitGroup) {
	defer wg.Done()

	for {
		// Exit check before each operation to avoid starting work after deadline.
		select {
		case <-ctx.Done():
			return
		default:
		}

		opType := metrics.OpRead
		if rand.Float64() >= r.cfg.ReadRatio {
			opType = metrics.OpWrite
		}

		start := time.Now()
		var err error
		if opType == metrics.OpRead {
			err = r.adapter.DoRead(ctx)
		} else {
			err = r.adapter.DoWrite(ctx)
		}
		latency := time.Since(start)

		// If the context fired during the operation, discard the result and exit.
		// The latency would include time blocked in the adapter's ctx.Done() select.
		if ctx.Err() != nil {
			return
		}

		select {
		case ch <- metrics.OperationResult{
			OpType:   opType,
			Latency:  latency,
			HasError: err != nil,
		}:
		case <-ctx.Done():
			return
		}
	}
}
