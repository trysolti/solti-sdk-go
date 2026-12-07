package solti

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	apiKeyHeader    = "X-Solti-API-Key"
	projectHeader   = "X-Solti-Project-Id"
	defaultTimeout  = 30 * time.Second
	defaultMaxRetry = 2
)

// Client is a client for the Solti Platform API. Construct with [NewClient].
//
// Resource namespaces hang off the client:
//
//	client.Jobs          job submission, polling, cancellation
//	client.Workflows     DAG workflows
//	client.Cronjobs      periodic job definitions
//	client.Connections   stored cloud credentials
//	client.Keys          API key management (admin role)
//	client.Resources     storage/repository/VM-pool discovery
//	client.AgentSessions interactive agent sessions (change 134)
type Client struct {
	apiKey    string
	apiURL    string
	projectID string
	timeout   time.Duration
	maxRetry  int
	http      *http.Client

	Jobs          *JobsResource
	Workflows     *WorkflowsResource
	Cronjobs      *CronjobsResource
	Connections   *ConnectionsResource
	Keys          *KeysResource
	Resources     *ResourcesResource
	AgentSessions *AgentSessionsResource
}

// Option configures a [Client].
type Option func(*clientConfig) error

type clientConfig struct {
	apiKey    string
	apiURL    string
	projectID string
	timeout   time.Duration
	maxRetry  int
	http      *http.Client
}

// WithAPIKey sets the API key (first-party `sk_` key). Overrides
// SOLTI_API_KEY. Required unless the environment variable is set.
func WithAPIKey(key string) Option {
	return func(c *clientConfig) error {
		c.apiKey = key
		return nil
	}
}

// WithBaseURL overrides the API base URL (default https://api.solti.run/1,
// or SOLTI_API_URL). Do NOT pass per-project wildcard hosts — project
// selection is done with the X-Solti-Project-Id header.
func WithBaseURL(url string) Option {
	return func(c *clientConfig) error {
		c.apiURL = url
		return nil
	}
}

// WithProjectID scopes all requests to a project via the
// X-Solti-Project-Id header. Overrides SOLTI_PROJECT_ID.
func WithProjectID(id string) Option {
	return func(c *clientConfig) error {
		c.projectID = id
		return nil
	}
}

// WithTimeout sets the per-request HTTP timeout (default 30s).
func WithTimeout(d time.Duration) Option {
	return func(c *clientConfig) error {
		if d <= 0 {
			return fmt.Errorf("solti: WithTimeout requires a positive duration, got %s", d)
		}
		c.timeout = d
		return nil
	}
}

// WithHTTPClient supplies a custom *http.Client (its Timeout field is
// replaced by the WithTimeout value when one is set).
func WithHTTPClient(hc *http.Client) Option {
	return func(c *clientConfig) error {
		if hc == nil {
			return fmt.Errorf("solti: WithHTTPClient requires a non-nil client")
		}
		c.http = hc
		return nil
	}
}

// WithMaxRateLimitRetries sets how many times idempotent GET requests are
// retried on 429 (default 2). Mutations are never retried.
func WithMaxRateLimitRetries(n int) Option {
	return func(c *clientConfig) error {
		if n < 0 {
			return fmt.Errorf("solti: WithMaxRateLimitRetries requires a non-negative count, got %d", n)
		}
		c.maxRetry = n
		return nil
	}
}

// NewClient builds a [Client]. Configuration precedence: explicit options >
// SOLTI_API_KEY / SOLTI_API_URL / SOLTI_PROJECT_ID environment variables >
// defaults. Returns an error when no API key is available.
func NewClient(opts ...Option) (*Client, error) {
	cfg := clientConfig{
		apiURL:   DefaultAPIURL,
		timeout:  defaultTimeout,
		maxRetry: defaultMaxRetry,
	}
	for _, opt := range opts {
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.apiKey == "" {
		cfg.apiKey = os.Getenv("SOLTI_API_KEY")
	}
	if cfg.apiURL == DefaultAPIURL {
		if env := os.Getenv("SOLTI_API_URL"); env != "" {
			cfg.apiURL = env
		}
	}
	if cfg.projectID == "" {
		cfg.projectID = os.Getenv("SOLTI_PROJECT_ID")
	}
	if cfg.apiKey == "" {
		return nil, fmt.Errorf("solti: no API key provided. Pass WithAPIKey(...) or set the SOLTI_API_KEY environment variable")
	}
	cfg.apiURL = strings.TrimRight(cfg.apiURL, "/")

	httpClient := cfg.http
	if httpClient == nil {
		httpClient = &http.Client{}
	} else if cfg.timeout != defaultTimeout {
		cloned := *httpClient
		cloned.Timeout = cfg.timeout
		httpClient = &cloned
	}

	client := &Client{
		apiKey:    cfg.apiKey,
		apiURL:    cfg.apiURL,
		projectID: cfg.projectID,
		timeout:   cfg.timeout,
		maxRetry:  cfg.maxRetry,
		http:      httpClient,
	}
	client.Jobs = &JobsResource{client: client}
	client.Workflows = &WorkflowsResource{client: client}
	client.Cronjobs = &CronjobsResource{client: client}
	client.Connections = &ConnectionsResource{client: client}
	client.Keys = &KeysResource{client: client}
	client.Resources = &ResourcesResource{client: client}
	client.AgentSessions = &AgentSessionsResource{client: client}
	return client, nil
}

// APIKey reports the configured API key (useful for diagnostics; do not log it).
func (c *Client) APIKey() string { return c.apiKey }

// ProjectID reports the configured project scope ("" when unset).
func (c *Client) ProjectID() string { return c.projectID }

// BaseURL reports the configured API base URL.
func (c *Client) BaseURL() string { return c.apiURL }

// requestMetadata carries method/path for error reporting.
func (c *Client) requestMetadata(method, path string) *requestMetadata {
	return &requestMetadata{method: method, path: path}
}

// do performs one API call and returns the raw response body (nil when the
// response is empty). GET requests auto-retry on 429 up to maxRetry times,
// sleeping Retry-After between attempts; every other status >= 400 returns
// an [*Error].
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, error) {
	metadata := c.requestMetadata(method, path)
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("solti: encode request payload: %w", err)
		}
		payload = encoded
	}

	for attempt := 0; ; attempt++ {
		target := c.apiURL + "/" + strings.TrimLeft(path, "/")
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("solti: build request: %w", err)
		}
		request.Header.Set(apiKeyHeader, c.apiKey)
		if c.projectID != "" {
			request.Header.Set(projectHeader, c.projectID)
		}
		if payload != nil {
			request.Header.Set("Content-Type", "application/json")
		}
		request.Header.Set("Accept", "application/json")

		response, err := c.http.Do(request)
		if err != nil {
			return nil, fmt.Errorf("solti: %s %s: %w", method, path, err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, 16<<20))
		response.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("solti: read response: %w", readErr)
		}

		if response.StatusCode == http.StatusTooManyRequests {
			if method == http.MethodGet && attempt < c.maxRetry {
				sleep := parseRetryAfter(response.Header.Get("Retry-After"))
				if err := sleepContext(ctx, sleep); err != nil {
					return nil, err
				}
				continue
			}
			return nil, newAPIError(response.StatusCode, raw, response.Header, metadata)
		}
		if response.StatusCode >= 400 {
			return nil, newAPIError(response.StatusCode, raw, response.Header, metadata)
		}
		if len(raw) == 0 || response.StatusCode == http.StatusNoContent {
			return nil, nil
		}
		return json.RawMessage(raw), nil
	}
}

// sleepContext sleeps for d, aborting early when ctx is cancelled.
func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// decodeJSON unmarshals a response body into out (no-op when body is nil).
func decodeJSON(body json.RawMessage, out any) error {
	if len(body) == 0 || out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("solti: decode response: %w", err)
	}
	return nil
}
