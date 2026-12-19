package cwaadapter

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	cwa "github.com/minchao/go-cwa"
)

// TaipeiLocation is the fixed UTC+8 timezone for Taiwan (no daylight saving time),
// avoiding tzdata lookup failures in minimal/distroless containers or Windows.
var TaipeiLocation = cwa.Taipei

const defaultMaxOutputBytes = 32 * 1024 // 32 KiB unified output budget

func formatTaipeiTime(t time.Time) string {
	return t.In(TaipeiLocation).Format(time.RFC3339)
}

// isExpiredCAPTime reports whether a CAP alert's expires timestamp is at or before now.
// Empty or unparseable timestamps return false (fail-open) so valid alerts are never silently dropped.
func isExpiredCAPTime(expires string, now time.Time) bool {
	s := strings.TrimSpace(expires)
	if s == "" {
		return false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return !t.After(now)
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, TaipeiLocation); err == nil {
			return !t.After(now)
		}
	}
	return false
}

// parseMetricFloat converts a CWA numeric string into *float64, returning nil for
// empty strings or CWA missing-observation sentinels (-99, -998, -999, -9999, X, -).
func parseMetricFloat(raw string) *float64 {
	s := strings.TrimSpace(raw)
	if s == "" || isMissingSentinel(s) {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	if v == -99 || v == -998 || v == -999 || v == -9999 {
		return nil
	}
	return &v
}

// cleanTextField strips whitespace and returns "" when raw is a CWA missing sentinel.
func cleanTextField(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || isMissingSentinel(s) {
		return ""
	}
	return s
}

func isMissingSentinel(s string) bool {
	switch strings.ToUpper(s) {
	case "-", "--", "X", "N/A", "NULL", "NONE", "-99", "-99.0", "-99.00", "-998", "-998.0", "-999", "-999.0", "-9999":
		return true
	default:
		return false
	}
}

// fitOutputBudget trims a slice inside out using binary search so the serialized JSON stays
// within maxBytes. When trimming occurs, markTruncated is invoked before sizing so the
// truncated flag and hint are included in the byte budget.
func fitOutputBudget[T any](maxBytes int, out *T, count func() int, shrink func(newLen int), markTruncated func()) {
	if maxBytes <= 0 {
		return
	}
	b, err := json.Marshal(out)
	if err != nil || len(b) <= maxBytes {
		return
	}
	n := count()
	if n == 0 {
		return
	}

	markTruncated()

	// Binary search for the largest prefix length k in [0, n-1] that fits within maxBytes.
	lo, hi := 0, n-1
	best := 0
	for lo <= hi {
		mid := lo + (hi-lo)/2
		shrink(mid)
		b, err := json.Marshal(out)
		if err == nil && len(b) <= maxBytes {
			best = mid
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	shrink(best)
}
