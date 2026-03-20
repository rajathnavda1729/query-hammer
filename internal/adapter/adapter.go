// Package adapter defines the DBAdapter interface and the factory registry
// for resolving adapter implementations by name.
package adapter

import (
	"context"
	"fmt"
)

// AdapterConfig carries the parameters an adapter needs during initialisation.
// Passing this struct (rather than a bare connection string) lets adapters
// configure connection pool sizes and payload generation consistently.
type AdapterConfig struct {
	ConnectionString string
	Concurrency      int
	PayloadSizeBytes int
}

// DBAdapter is the core interface every database backend must implement.
// The execution engine is fully agnostic of the underlying database; it
// interacts exclusively through this interface.
type DBAdapter interface {
	// Init establishes the connection pool and verifies connectivity.
	Init(ctx context.Context, cfg AdapterConfig) error

	// Seed populates the target table/keyspace with recordCount fresh records.
	// Implementations must be idempotent (drop and recreate on repeated calls).
	Seed(ctx context.Context, recordCount int) error

	// DoRead performs a single random read operation.
	DoRead(ctx context.Context) error

	// DoWrite performs a single random write operation.
	DoWrite(ctx context.Context) error

	// Close gracefully drains the connection pool and releases resources.
	Close() error
}

// registry maps adapter names to zero-argument constructor functions.
var registry = map[string]func() DBAdapter{}

// Register adds a named adapter constructor to the registry.
// Adapters call this in an init() function so they self-register on import.
func Register(name string, fn func() DBAdapter) {
	registry[name] = fn
}

// NewAdapter returns a fresh, uninitialised DBAdapter for the given name.
// Returns an error if the name is not registered.
func NewAdapter(name string) (DBAdapter, error) {
	fn, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("unknown adapter: %q (registered: %v)", name, registeredNames())
	}
	return fn(), nil
}

// registeredNames returns a sorted slice of all registered adapter names,
// used in error messages.
func registeredNames() []string {
	names := make([]string, 0, len(registry))
	for k := range registry {
		names = append(names, k)
	}
	return names
}
