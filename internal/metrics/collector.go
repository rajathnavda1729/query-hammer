package metrics

import (
	"sync/atomic"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"
)

// histConfig defines the HDR Histogram range and precision used for all
// latency measurements. Range: 1µs – 60s, 3 significant decimal digits.
const (
	histMinUs  = 1
	histMaxUs  = 60_000_000
	histSigFig = 3
)

// Collector accumulates OperationResults from the results channel produced by
// the Runner. It maintains separate HDR Histograms for reads and writes so
// their latency distributions can be reported independently (DQ-1).
//
// Usage:
//
//	c := metrics.NewCollector()
//	go c.Collect(runner.ResultsChan()) // start before runner.Run()
//	runner.Run(ctx)                    // blocks until done; closes channel
//	summary := c.Summary(...)          // safe to call after Collect returns
type Collector struct {
	readHist  *hdrhistogram.Histogram
	writeHist *hdrhistogram.Histogram

	totalOps    atomic.Int64
	totalErrors atomic.Int64
	readOps     atomic.Int64
	readErrors  atomic.Int64
	writeOps    atomic.Int64
	writeErrors atomic.Int64
}

// NewCollector creates a Collector with freshly initialised histograms.
func NewCollector() *Collector {
	return &Collector{
		readHist:  hdrhistogram.New(histMinUs, histMaxUs, histSigFig),
		writeHist: hdrhistogram.New(histMinUs, histMaxUs, histSigFig),
	}
}

// Collect drains results until the channel is closed. It must be called in a
// dedicated goroutine before runner.Run() is invoked so the buffered channel
// does not fill and stall workers. Collect returns once the channel closes,
// at which point Summary() may be called safely.
func (c *Collector) Collect(results <-chan OperationResult) {
	for res := range results {
		latencyUs := res.Latency.Microseconds()
		// Clamp to histogram range; values outside [1, 60_000_000] would panic.
		if latencyUs < histMinUs {
			latencyUs = histMinUs
		} else if latencyUs > histMaxUs {
			latencyUs = histMaxUs
		}

		c.totalOps.Add(1)
		if res.HasError {
			c.totalErrors.Add(1)
		}

		if res.OpType == OpRead {
			c.readOps.Add(1)
			if res.HasError {
				c.readErrors.Add(1)
			}
			_ = c.readHist.RecordValue(latencyUs)
		} else {
			c.writeOps.Add(1)
			if res.HasError {
				c.writeErrors.Add(1)
			}
			_ = c.writeHist.RecordValue(latencyUs)
		}
	}
}

// LiveOps returns the total operation count recorded so far. It is safe to call
// concurrently with Collect and is used by the live progress reporter.
func (c *Collector) LiveOps() int64 {
	return c.totalOps.Load()
}

// Summary builds a BenchmarkSummary from the accumulated histogram data.
// It must be called after Collect has returned (i.e. after the results channel
// has been closed and fully drained).
func (c *Collector) Summary(runID, database string, concurrency int, duration time.Duration) BenchmarkSummary {
	totalOps := c.totalOps.Load()
	durationSec := duration.Seconds()

	var throughput float64
	if durationSec > 0 {
		throughput = float64(totalOps) / durationSec
	}

	return BenchmarkSummary{
		RunID:       runID,
		Database:    database,
		Concurrency: concurrency,
		DurationSec: durationSec,
		TotalOps:    totalOps,
		Throughput:  throughput,
		Errors:      c.totalErrors.Load(),
		ReadStats:   extractStats(c.readHist, c.readOps.Load(), c.readErrors.Load()),
		WriteStats:  extractStats(c.writeHist, c.writeOps.Load(), c.writeErrors.Load()),
	}
}

// extractStats converts an HDR Histogram into an OperationStats value.
// Latencies stored in microseconds are converted to milliseconds for output.
func extractStats(hist *hdrhistogram.Histogram, count, errors int64) OperationStats {
	percentiles := make(map[string]float64)

	if count > 0 {
		toMs := func(us int64) float64 { return float64(us) / 1000.0 }
		percentiles["min"] = toMs(hist.Min())
		percentiles["p50"] = toMs(hist.ValueAtQuantile(50))
		percentiles["p90"] = toMs(hist.ValueAtQuantile(90))
		percentiles["p95"] = toMs(hist.ValueAtQuantile(95))
		percentiles["p99"] = toMs(hist.ValueAtQuantile(99))
		percentiles["max"] = toMs(hist.Max())
	}

	return OperationStats{
		Count:       count,
		Errors:      errors,
		Percentiles: percentiles,
	}
}
