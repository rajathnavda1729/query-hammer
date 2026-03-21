// Package config handles parsing of workload configuration files.
// YAML is the primary format; JSON is supported as a fallback, detected by
// file extension (.yaml/.yml vs .json).
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// WorkloadConfig defines all parameters for a single benchmark run.
// It is populated from a YAML or JSON workload file supplied via --config.
type WorkloadConfig struct {
	// Name is a human-readable label embedded in the run ID and reports.
	Name string `yaml:"name" json:"name"`

	// Adapter selects the database backend (e.g. "postgres", "redis", "mock").
	Adapter string `yaml:"adapter" json:"adapter"`

	// ConnectionString is the DSN passed to the chosen adapter's Init method.
	ConnectionString string `yaml:"connection_string" json:"connection_string"`

	// Concurrency is the number of parallel worker goroutines.
	Concurrency int `yaml:"concurrency" json:"concurrency"`

	// Duration is the length of the steady-state (metric-recording) phase.
	Duration time.Duration `yaml:"duration" json:"duration"`

	// WarmupDuration is the length of the warmup phase; metrics are discarded.
	WarmupDuration time.Duration `yaml:"warmup_duration" json:"warmup_duration"`

	// RecordCount is the number of rows/keys the Seed phase will create.
	RecordCount int `yaml:"record_count" json:"record_count"`

	// ReadRatio is the fraction of operations that should be reads (0.0–1.0).
	// The remainder are writes. Example: 0.7 means 70% reads, 30% writes.
	ReadRatio float64 `yaml:"read_ratio" json:"read_ratio"`

	// PayloadSizeBytes is the size in bytes of the random value written by DoWrite.
	PayloadSizeBytes int `yaml:"payload_size_bytes" json:"payload_size_bytes"`
}

// Load reads and parses a workload config file.
// The format is determined by the file extension:
//   - .yaml / .yml  → YAML
//   - .json         → JSON
func Load(path string) (*WorkloadConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: reading file %q: %w", path, err)
	}

	var cfg WorkloadConfig

	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".yaml", ".yml":
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("config: parsing YAML %q: %w", path, err)
		}
	case ".json":
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("config: parsing JSON %q: %w", path, err)
		}
	default:
		return nil, fmt.Errorf("config: unsupported file extension %q (use .yaml, .yml, or .json)", ext)
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config: validation failed: %w", err)
	}

	return &cfg, nil
}

// noConnectionStringAdapters lists adapters that do not require a connection
// string (e.g. the mock adapter used for unit testing).
var noConnectionStringAdapters = map[string]bool{
	"mock": true,
}

// validate performs sanity checks on the parsed config.
func (c *WorkloadConfig) validate() error {
	if c.Adapter == "" {
		return fmt.Errorf("adapter must not be empty")
	}
	if c.Concurrency <= 0 {
		return fmt.Errorf("concurrency must be > 0, got %d", c.Concurrency)
	}
	if c.Duration <= 0 {
		return fmt.Errorf("duration must be > 0, got %s", c.Duration)
	}
	if c.WarmupDuration < 0 {
		return fmt.Errorf("warmup_duration must be >= 0, got %s", c.WarmupDuration)
	}
	if c.ReadRatio < 0 || c.ReadRatio > 1 {
		return fmt.Errorf("read_ratio must be between 0.0 and 1.0, got %f", c.ReadRatio)
	}
	if c.RecordCount <= 0 {
		return fmt.Errorf("record_count must be > 0, got %d", c.RecordCount)
	}
	if c.PayloadSizeBytes < 0 {
		return fmt.Errorf("payload_size_bytes must be >= 0, got %d", c.PayloadSizeBytes)
	}
	if !noConnectionStringAdapters[c.Adapter] && c.ConnectionString == "" {
		return fmt.Errorf("connection_string is required for adapter %q", c.Adapter)
	}
	return nil
}
