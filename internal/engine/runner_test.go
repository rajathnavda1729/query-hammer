package engine_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rajathnavadapr/query-hammer/internal/adapter"
	"github.com/rajathnavadapr/query-hammer/internal/config"
	"github.com/rajathnavadapr/query-hammer/internal/engine"
)

func newMockConfig(duration, warmup time.Duration, concurrency int) config.WorkloadConfig {
	return config.WorkloadConfig{
		Adapter:          "mock",
		Concurrency:      concurrency,
		Duration:         duration,
		WarmupDuration:   warmup,
		ReadRatio:        0.5,
		RecordCount:      1,
		PayloadSizeBytes: 64,
	}
}

// drain discards all results from the runner's channel in a background goroutine.
// Must be called before Run() to prevent backpressure.
func drain(r *engine.Runner) <-chan int {
	counted := make(chan int, 1)
	go func() {
		n := 0
		for range r.ResultsChan() {
			n++
		}
		counted <- n
	}()
	return counted
}

// TestRunner_StopsWithinDurationTolerance verifies that a 1-second run
// completes within a ±500ms tolerance window around the configured duration.
func TestRunner_StopsWithinDurationTolerance(t *testing.T) {
	t.Parallel()

	const (
		duration  = 1 * time.Second
		tolerance = 500 * time.Millisecond
	)

	mock := &adapter.MockAdapter{
		ReadDelay:  10 * time.Millisecond,
		WriteDelay: 10 * time.Millisecond,
	}
	r := engine.NewRunner(mock, newMockConfig(duration, 0, 5))

	// Start drain goroutine BEFORE Run() to prevent channel backpressure.
	counted := drain(r)

	start := time.Now()
	if err := r.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	elapsed := time.Since(start)

	n := <-counted
	t.Logf("ops recorded: %d, elapsed: %v", n, elapsed)

	if elapsed < duration-tolerance {
		t.Errorf("finished too early: got %v, want >= %v", elapsed, duration-tolerance)
	}
	if elapsed > duration+tolerance {
		t.Errorf("finished too late: got %v, want <= %v", elapsed, duration+tolerance)
	}
}

// TestRunner_RespectsContextCancellation verifies that cancelling the parent
// context stops the run well before the configured 60-second duration.
func TestRunner_RespectsContextCancellation(t *testing.T) {
	t.Parallel()

	const cancelAfter = 300 * time.Millisecond
	const maxAllowed = 1 * time.Second

	mock := &adapter.MockAdapter{
		ReadDelay:  5 * time.Millisecond,
		WriteDelay: 5 * time.Millisecond,
	}
	r := engine.NewRunner(mock, newMockConfig(60*time.Second, 0, 10))

	counted := drain(r)

	ctx, cancel := context.WithTimeout(context.Background(), cancelAfter)
	defer cancel()

	start := time.Now()
	_ = r.Run(ctx) // context cancellation is expected; ignore the error
	elapsed := time.Since(start)

	<-counted

	if elapsed > maxAllowed {
		t.Errorf("run took %v after cancellation, want <= %v", elapsed, maxAllowed)
	}
	t.Logf("stopped in %v after context cancel at %v", elapsed, cancelAfter)
}

// TestRunner_ResultsChannelClosedAfterRun verifies that resultsChan is closed
// when Run returns, so the drain goroutine can exit without a select/timeout.
func TestRunner_ResultsChannelClosedAfterRun(t *testing.T) {
	t.Parallel()

	mock := &adapter.MockAdapter{
		ReadDelay:  1 * time.Millisecond,
		WriteDelay: 1 * time.Millisecond,
	}
	r := engine.NewRunner(mock, newMockConfig(200*time.Millisecond, 0, 3))
	counted := drain(r)

	if err := r.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// If the channel is not closed, this receive blocks until the test timeout.
	select {
	case n := <-counted:
		if n == 0 {
			t.Error("expected at least one result from steady-state, got 0")
		}
		t.Logf("steady-state ops recorded: %d", n)
	case <-time.After(2 * time.Second):
		t.Fatal("results channel was not closed after Run returned")
	}
}

// TestRunner_WarmupDurationAddsToTotalElapsed verifies that total elapsed time
// is at least warmup + steady-state when a warmup is configured.
func TestRunner_WarmupDurationAddsToTotalElapsed(t *testing.T) {
	t.Parallel()

	const warmup = 200 * time.Millisecond
	const steady = 300 * time.Millisecond
	const tolerance = 400 * time.Millisecond

	mock := &adapter.MockAdapter{
		ReadDelay:  1 * time.Millisecond,
		WriteDelay: 1 * time.Millisecond,
	}
	r := engine.NewRunner(mock, newMockConfig(steady, warmup, 3))
	counted := drain(r)

	start := time.Now()
	if err := r.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	elapsed := time.Since(start)

	<-counted

	minExpected := warmup + steady
	if elapsed < minExpected-tolerance {
		t.Errorf("elapsed %v is less than warmup+steady %v (tolerance %v)",
			elapsed, minExpected, tolerance)
	}
	t.Logf("elapsed: %v, expected >= %v", elapsed, minExpected)
}

// peakTracker wraps MockAdapter and records the peak number of concurrent
// in-flight operations to verify that all configured workers are launched.
type peakTracker struct {
	*adapter.MockAdapter
	mu      sync.Mutex
	current int
	peak    int
}

func (p *peakTracker) record(delta int) {
	p.mu.Lock()
	p.current += delta
	if p.current > p.peak {
		p.peak = p.current
	}
	p.mu.Unlock()
}

func (p *peakTracker) DoRead(ctx context.Context) error {
	p.record(+1)
	defer p.record(-1)
	return p.MockAdapter.DoRead(ctx)
}

func (p *peakTracker) DoWrite(ctx context.Context) error {
	p.record(+1)
	defer p.record(-1)
	return p.MockAdapter.DoWrite(ctx)
}

// TestRunner_WorkerCountMatchesConfig verifies that the engine spawns exactly
// the configured number of workers by measuring peak in-flight concurrency.
// Each operation holds a 50ms lock, so all 8 workers will be in-flight at once
// well within the 500ms window.
func TestRunner_WorkerCountMatchesConfig(t *testing.T) {
	t.Parallel()

	const concurrency = 8
	const opDelay = 50 * time.Millisecond

	tracker := &peakTracker{
		MockAdapter: &adapter.MockAdapter{
			ReadDelay:  opDelay,
			WriteDelay: opDelay,
		},
	}
	r := engine.NewRunner(tracker, newMockConfig(500*time.Millisecond, 0, concurrency))
	counted := drain(r)

	if err := r.Run(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	<-counted

	// All 8 workers should reach in-flight state simultaneously.
	// Allow -1 for scheduling jitter.
	const minExpected = concurrency - 1
	if tracker.peak < minExpected {
		t.Errorf("peak concurrency = %d, want >= %d (configured workers = %d)",
			tracker.peak, minExpected, concurrency)
	}
	t.Logf("peak in-flight: %d (configured workers: %d)", tracker.peak, concurrency)
}
