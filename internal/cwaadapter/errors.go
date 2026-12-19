package cwaadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	cwa "github.com/minchao/go-cwa"
)

const (
	maxFallbackErrorBytes = 200
	maxLoggedErrorBytes   = 256
)

// wrapFetchError converts raw go-cwa / HTTP transport errors into concise, LLM-friendly messages.
// It strips request URLs and raw upstream error bodies while optionally logging a bounded
// diagnostic summary to stderr via c.logger.
func (c *Client) wrapFetchError(op, datasetID string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}

	c.logUpstreamError(op, datasetID, err)
	return translateUpstreamError(op, datasetID, err, c.now())
}

func (c *Client) logUpstreamError(op, datasetID string, err error) {
	if c == nil || c.logger == nil {
		return
	}
	var apiErr *cwa.ErrorResponse
	if errors.As(err, &apiErr) && apiErr.Response != nil {
		c.logger.Warn("upstream CWA API error",
			"op", op,
			"dataset", datasetID,
			"status", apiErr.StatusCode,
			"body_snippet", truncateString(apiErr.Message, maxLoggedErrorBytes),
		)
		return
	}
	c.logger.Warn("upstream CWA request failed",
		"op", op,
		"dataset", datasetID,
		"error", truncateString(err.Error(), maxLoggedErrorBytes),
	)
}

func translateUpstreamError(op, datasetID string, err error, now time.Time) error {
	prefix := op
	if datasetID != "" {
		prefix = fmt.Sprintf("%s (%s)", op, datasetID)
	}

	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: CWA API request timed out; try narrowing your query or retrying (%w)", prefix, context.DeadlineExceeded)
	}

	var apiErr *cwa.ErrorResponse
	if errors.As(err, &apiErr) {
		if apiErr.Response == nil {
			return fmt.Errorf("%s: CWA API returned an error; retry later", prefix)
		}
		code := apiErr.StatusCode
		switch {
		case code == http.StatusUnauthorized:
			return fmt.Errorf("%s: invalid or unauthorized CWA_API_KEY (HTTP 401); verify your key at https://opendata.cwa.gov.tw/", prefix)
		case code == http.StatusForbidden:
			return fmt.Errorf("%s: access forbidden by CWA API (HTTP 403); verify CWA_API_KEY permissions", prefix)
		case code == http.StatusBadRequest:
			return fmt.Errorf("%s: CWA API rejected the request parameters (HTTP 400); check filter values and formats", prefix)
		case code == http.StatusNotFound:
			return fmt.Errorf("%s: CWA dataset or endpoint not found (HTTP 404)", prefix)
		case code == http.StatusTooManyRequests:
			if wait := parseRetryAfter(apiErr.Header.Get("Retry-After"), now); wait > 0 {
				secs := int(math.Ceil(wait.Seconds()))
				return fmt.Errorf("%s: CWA API rate limit exceeded (HTTP 429); retry after ~%ds", prefix, secs)
			}
			return fmt.Errorf("%s: CWA API rate limit exceeded (HTTP 429); retry later", prefix)
		case code >= 500 && code <= 599:
			return fmt.Errorf("%s: CWA API service temporarily unavailable (HTTP %d); retry later", prefix, code)
		default:
			return fmt.Errorf("%s: CWA API returned HTTP %d", prefix, code)
		}
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if urlErr.Timeout() {
			return fmt.Errorf("%s: CWA API request timed out; try narrowing your query or retrying (%w)", prefix, context.DeadlineExceeded)
		}
		return fmt.Errorf("%s: failed to reach CWA API (network error); retry later", prefix)
	}

	var syntaxErr *json.SyntaxError
	var unmarshalErr *json.UnmarshalTypeError
	if errors.As(err, &syntaxErr) || errors.As(err, &unmarshalErr) || strings.Contains(err.Error(), "error decoding body:") {
		return fmt.Errorf("%s: CWA API returned an unexpected response format; retry later", prefix)
	}

	return fmt.Errorf("%s: %s", prefix, truncateString(err.Error(), maxFallbackErrorBytes))
}

func parseRetryAfter(raw string, now time.Time) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil {
		d := t.Sub(now)
		if d > 0 {
			return d
		}
	}
	return 0
}

func truncateString(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	// Avoid splitting a multi-byte UTF-8 rune.
	cut := maxBytes
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "..."
}
