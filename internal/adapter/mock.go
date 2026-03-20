package adapter

import (
	"context"
	"fmt"
	"math/rand"
	"time"
)

// MockAdapter is a no-op adapter used for unit testing and local development.
// It simulates database operations with configurable per-operation latency
// and a probabilistic error rate — no external infrastructure required.
type MockAdapter struct {
	// ReadDelay is the artificial latency added to each DoRead call.
	ReadDelay time.Duration

	// WriteDelay is the artificial latency added to each DoWrite call.
	WriteDelay time.Duration

	// ErrorRate is the probability (0.0–1.0) that an operation returns an error.
	ErrorRate float64

	cfg AdapterConfig
}

func init() {
	Register("mock", func() DBAdapter {
		return &MockAdapter{
			ReadDelay:  5 * time.Millisecond,
			WriteDelay: 5 * time.Millisecond,
		}
	})
}

// Init stores the adapter config. MockAdapter requires no real connection.
func (m *MockAdapter) Init(_ context.Context, cfg AdapterConfig) error {
	m.cfg = cfg
	return nil
}

// Seed is a no-op for MockAdapter; there is no real data store to populate.
func (m *MockAdapter) Seed(_ context.Context, _ int) error {
	return nil
}

// DoRead simulates a read operation by sleeping for ReadDelay, then
// probabilistically returning an error based on ErrorRate.
func (m *MockAdapter) DoRead(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(m.ReadDelay):
	}
	if m.ErrorRate > 0 && rand.Float64() < m.ErrorRate {
		return fmt.Errorf("mock: simulated read error")
	}
	return nil
}

// DoWrite simulates a write operation by sleeping for WriteDelay, then
// probabilistically returning an error based on ErrorRate.
func (m *MockAdapter) DoWrite(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(m.WriteDelay):
	}
	if m.ErrorRate > 0 && rand.Float64() < m.ErrorRate {
		return fmt.Errorf("mock: simulated write error")
	}
	return nil
}

// Close is a no-op for MockAdapter.
func (m *MockAdapter) Close() error {
	return nil
}
