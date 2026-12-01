package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const (
	maxAttempts    = 3
	defaultBackoff = 500 * time.Millisecond
	maxSnippet     = 200
)

// client is the shared HTTP plumbing for the Sonarr and Radarr clients.
type client struct {
	baseURL string
	apiKey  string
	http    *http.Client
	log     *slog.Logger
	backoff time.Duration // base delay; doubled after each failed attempt
}

func newClient(baseURL, apiKey string, timeout time.Duration, log *slog.Logger) *client {
	if log == nil {
		log = slog.Default()
	}
	return &client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		http:    &http.Client{Timeout: timeout},
		log:     log,
		backoff: defaultBackoff,
	}
}

// do performs a request with retries on 5xx and network errors and, when out
// is non-nil, decodes the JSON response into it. body may be nil.
func (c *client) do(ctx context.Context, method, path string, body []byte, out any) error {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			if lastErr != nil {
				return fmt.Errorf("%w (last error: %v)", err, lastErr)
			}
			return err
		}
		retryable, err := c.once(ctx, method, path, body, out)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || attempt == maxAttempts || ctx.Err() != nil {
			return err
		}
		delay := c.backoff << (attempt - 1)
		c.log.Warn("arr request failed, retrying",
			"method", method, "path", path, "attempt", attempt,
			"max_attempts", maxAttempts, "retry_in", delay, "error", err)
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return fmt.Errorf("%w (last error: %v)", ctx.Err(), lastErr)
		case <-t.C:
		}
	}
	return lastErr
}

// once performs a single attempt. The bool reports whether the error is retryable.
func (c *client) once(ctx context.Context, method, path string, body []byte, out any) (bool, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return false, fmt.Errorf("%s %s: build request: %w", method, path, err)
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// Strip the URL from *url.Error; it is already in our prefix.
		var ue interface{ Unwrap() error }
		if errors.As(err, &ue) && ue.Unwrap() != nil {
			err = ue.Unwrap()
		}
		return ctx.Err() == nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxSnippet+1))
		snippet := strings.TrimSpace(string(b))
		if len(snippet) > maxSnippet {
			snippet = snippet[:maxSnippet] + "..."
		}
		return resp.StatusCode >= 500, fmt.Errorf("%s %s: unexpected status %d: %s",
			method, path, resp.StatusCode, snippet)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return false, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return false, fmt.Errorf("%s %s: decode response: %w", method, path, err)
	}
	return false, nil
}
