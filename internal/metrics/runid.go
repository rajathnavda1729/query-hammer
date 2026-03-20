package metrics

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// GenerateRunID produces a human-readable, collision-resistant run identifier.
//
// Format: <adapter>_<config_name>_<timestamp>_<rand4>
// Example: postgres_read-heavy_20260321T143022_a7f3
//
// The timestamp is UTC, compact ISO 8601. The 4-character hex suffix comes
// from crypto/rand to prevent collisions when multiple runs start in the
// same second (DQ-7).
func GenerateRunID(adapterName, configName string) string {
	timestamp := time.Now().UTC().Format("20060102T150405")
	suffix := randomHex4()
	return fmt.Sprintf("%s_%s_%s_%s",
		sanitize(adapterName),
		sanitize(configName),
		timestamp,
		suffix,
	)
}

// sanitize lowercases the string and replaces whitespace and underscores
// with hyphens so the run ID is safe to use as a filename component.
func sanitize(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r
		case r >= '0' && r <= '9':
			return r
		case r == '-':
			return r
		default:
			return '-'
		}
	}, s)
	// Collapse consecutive hyphens.
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}

// randomHex4 returns 4 cryptographically random hex characters.
// Falls back to a timestamp-derived value if crypto/rand is unavailable.
func randomHex4() string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		// Extremely unlikely; use nanosecond entropy as fallback.
		ns := time.Now().UnixNano()
		return fmt.Sprintf("%04x", ns&0xffff)
	}
	return hex.EncodeToString(b)
}
