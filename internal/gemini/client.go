// Package gemini is the API layer: it knows how to talk to the Gemini API and
// nothing about cobra. It receives already-resolved credentials; it never reads
// the environment itself.
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client is a Gemini API client.
type Client struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
	// Retries is the number of retries after the first attempt. 429 and 5xx are
	// retried with exponential backoff; everything else is returned as is.
	Retries int
	// Sleep is swapped out in tests so backoff does not really wait.
	Sleep func(time.Duration)
}

// New builds a client. timeout applies to each individual HTTP attempt.
func New(apiKey, baseURL string, timeout time.Duration, retries int) *Client {
	return &Client{
		APIKey:  apiKey,
		BaseURL: strings.TrimSuffix(baseURL, "/"),
		HTTP:    &http.Client{Timeout: timeout},
		Retries: retries,
		Sleep:   time.Sleep,
	}
}

// APIError is a non-2xx response. The status is kept separate from the message
// so that callers can decide what is retryable and what is a dead end.
type APIError struct {
	StatusCode int
	Status     string
	Message    string
	Body       string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = strings.TrimSpace(e.Body)
	}
	if msg == "" {
		return fmt.Sprintf("HTTP %d %s", e.StatusCode, e.Status)
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, msg)
}

// Do performs a request against the API, retrying 429 and 5xx. path is
// absolute within the host ("/v1beta/models"); body may be nil.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, error) {
	endpoint := c.BaseURL + "/" + strings.TrimPrefix(path, "/")
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var lastErr error
	attempts := c.Retries + 1
	for attempt := range attempts {
		if attempt > 0 {
			delay := backoff(attempt, lastErr)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			c.sleep(delay)
		}

		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
		if err != nil {
			return nil, err
		}
		// The key goes in a header, never in the query string: query strings
		// end up in proxy logs and in shell history.
		req.Header.Set("x-goog-api-key", c.APIKey)
		req.Header.Set("User-Agent", "gemini-image-recognize-cli")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		data, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return data, nil
		}

		apiErr := &APIError{
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
			Message:    extractAPIMessage(data),
			Body:       string(data),
		}
		if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
			apiErr.Message = strings.TrimSpace(apiErr.Message + " (Retry-After: " + retryAfter + ")")
		}
		lastErr = apiErr
		if !retryable(resp.StatusCode) {
			return nil, apiErr
		}
	}
	return nil, lastErr
}

func (c *Client) sleep(d time.Duration) {
	if c.Sleep != nil {
		c.Sleep(d)
		return
	}
	time.Sleep(d)
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

// backoff honours Retry-After when the API sent one, and otherwise doubles from
// two seconds. A 429 from Gemini is a per-minute quota, so the floor is
// deliberately not sub-second.
func backoff(attempt int, lastErr error) time.Duration {
	if apiErr, ok := lastErr.(*APIError); ok {
		if d, ok := retryAfterDelay(apiErr.Message); ok {
			return d
		}
	}
	d := time.Duration(math.Pow(2, float64(attempt))) * time.Second
	if d > 60*time.Second {
		d = 60 * time.Second
	}
	return d
}

func retryAfterDelay(message string) (time.Duration, bool) {
	const marker = "Retry-After: "
	i := strings.Index(message, marker)
	if i < 0 {
		return 0, false
	}
	value := strings.TrimSuffix(strings.TrimSpace(message[i+len(marker):]), ")")
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 0 {
		return 0, false
	}
	if seconds > 120 {
		seconds = 120
	}
	return time.Duration(seconds) * time.Second, true
}

// extractAPIMessage pulls the human-readable part out of the Google API error
// envelope, so that the CLI prints "API key not valid" rather than 40 lines of
// JSON.
func extractAPIMessage(data []byte) string {
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ""
	}
	if envelope.Error.Message == "" {
		return envelope.Error.Status
	}
	if envelope.Error.Status != "" {
		return envelope.Error.Message + " (" + envelope.Error.Status + ")"
	}
	return envelope.Error.Message
}
