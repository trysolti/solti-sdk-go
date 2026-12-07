package solti

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors for [errors.Is] checks. Every API-derived [*Error] whose
// Kind matches wraps exactly one of these.
var (
	ErrAuthentication   = errors.New("solti: authentication failed (401)")
	ErrPermissionDenied = errors.New("solti: permission denied (403)")
	ErrNotFound         = errors.New("solti: resource not found (404)")
	ErrConflict         = errors.New("solti: conflicting resource (409)")
	ErrValidation       = errors.New("solti: validation failed (422)")
	ErrRateLimit        = errors.New("solti: rate limit exceeded (429)")
)

// ErrorKind classifies an API-derived error by its HTTP status, mirroring the
// shared SDK error taxonomy (constitution tools/sdk.md §5).
type ErrorKind int

// Error kinds. UnknownKind covers every non-classified status (>= 400).
const (
	UnknownKind ErrorKind = iota
	AuthenticationKind
	PermissionDeniedKind
	NotFoundKind
	ConflictKind
	ValidationKind
	RateLimitKind
)

// Error is the base type for all errors returned by API calls. Obtain it from
// a wrapped error with [errors.As]. Check the class with [errors.Is] against
// the Err* sentinels, or inspect Kind/Status directly.
//
// RateLimit errors additionally carry RetryAfter (server-provided, parsed)
// and RateLimitHeaders (the raw X-RateLimit-* subset).
type Error struct {
	Kind       ErrorKind
	Status     int              // HTTP status code (0 when not API-derived)
	Message    string           // extracted error message (detail/message/error/code)
	Payload    json.RawMessage  // raw response body, when present
	Header     http.Header      // response headers of the failing call
	RetryAfter time.Duration    // 429 only: parsed Retry-After (0 when absent)
	RateLimit  http.Header      // 429 only: X-RateLimit-* headers, original casing
	request    *requestMetadata // method/path of the failing call
}

type requestMetadata struct {
	method string
	path   string
}

// Error implements the error interface.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("solti: ")
	b.WriteString(e.Message)
	if e.request != nil && e.request.path != "" {
		fmt.Fprintf(&b, " (%s %s", e.request.method, e.request.path)
		if e.Status != 0 {
			fmt.Fprintf(&b, " -> HTTP %d", e.Status)
		}
		b.WriteString(")")
	} else if e.Status != 0 {
		fmt.Fprintf(&b, " (HTTP %d)", e.Status)
	}
	return b.String()
}

// Is reports whether target matches this error's class (sentinel or *Error).
func (e *Error) Is(target error) bool {
	switch target {
	case ErrAuthentication:
		return e.Kind == AuthenticationKind
	case ErrPermissionDenied:
		return e.Kind == PermissionDeniedKind
	case ErrNotFound:
		return e.Kind == NotFoundKind
	case ErrConflict:
		return e.Kind == ConflictKind
	case ErrValidation:
		return e.Kind == ValidationKind
	case ErrRateLimit:
		return e.Kind == RateLimitKind
	}
	var other *Error
	if errors.As(target, &other) {
		return other.Kind == e.Kind && other.Status == e.Status
	}
	return false
}

// kindForStatus maps an HTTP status to its error kind.
func kindForStatus(status int) ErrorKind {
	switch status {
	case http.StatusUnauthorized:
		return AuthenticationKind
	case http.StatusForbidden:
		return PermissionDeniedKind
	case http.StatusNotFound:
		return NotFoundKind
	case http.StatusConflict:
		return ConflictKind
	case http.StatusUnprocessableEntity:
		return ValidationKind
	case http.StatusTooManyRequests:
		return RateLimitKind
	default:
		return UnknownKind
	}
}

const (
	maxRateLimitRetryAfter     = 30 * time.Second
	defaultRateLimitRetryAfter = 5 * time.Second
)

// parseRetryAfter parses the Retry-After header (seconds). Missing or invalid
// values fall back to 5s, capped at 30s — CLI/Python/TS semantics.
func parseRetryAfter(value string) time.Duration {
	if value == "" {
		return defaultRateLimitRetryAfter
	}
	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil || seconds != seconds { // parse error or NaN
		return defaultRateLimitRetryAfter
	}
	d := time.Duration(seconds * float64(time.Second))
	if d < 0 {
		return defaultRateLimitRetryAfter
	}
	if d > maxRateLimitRetryAfter {
		return maxRateLimitRetryAfter
	}
	return d
}

// extractErrorMessage pulls a human-readable message from an error body,
// trying the JSON keys message, error, detail, code (first string value
// wins); the agent-sessions envelope {"error": {"code", "message"}} (api
// OpenAPI 0.7.0 Error schema, change 134) extracts its nested message/code.
// Falls back to raw text, then to a generic message. Matches the
// Python/TS extraction order.
func extractErrorMessage(status int, payload []byte) string {
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err == nil {
		for _, key := range []string{"message", "error", "detail", "code"} {
			value, ok := body[key]
			if !ok {
				continue
			}
			if s, ok := value.(string); ok && s != "" {
				return s
			}
			if key == "error" {
				if nested, ok := value.(map[string]any); ok {
					for _, nestedKey := range []string{"message", "code"} {
						if s, ok := nested[nestedKey].(string); ok && s != "" {
							return s
						}
					}
				}
			}
		}
	}
	text := strings.TrimSpace(string(payload))
	if text != "" && !json.Valid([]byte(text)) {
		return text
	}
	return fmt.Sprintf("Solti API error (HTTP %d)", status)
}

// newAPIError builds an [*Error] from a failed HTTP response.
func newAPIError(status int, body []byte, header http.Header, req *requestMetadata) *Error {
	var payload json.RawMessage
	if len(body) > 0 {
		payload = json.RawMessage(body)
	}
	err := &Error{
		Kind:    kindForStatus(status),
		Status:  status,
		Message: extractErrorMessage(status, body),
		Payload: payload,
		Header:  header,
		request: req,
	}
	if err.Kind == RateLimitKind {
		err.RetryAfter = parseRetryAfter(header.Get("Retry-After"))
		err.RateLimit = filterRateLimitHeaders(header)
	}
	return err
}

// filterRateLimitHeaders preserves the raw casing of X-RateLimit-* headers.
func filterRateLimitHeaders(header http.Header) http.Header {
	out := http.Header{}
	for name, values := range header {
		if strings.HasPrefix(strings.ToLower(name), "x-ratelimit-") {
			out[name] = values
		}
	}
	return out
}

// WorkloadFailedError is returned by [Job.WaitUntilComplete] when the workload
// ends in `failed` (or reports a non-zero exit code).
type WorkloadFailedError struct {
	// Name of the failed job.
	Name string
	// ExitCode reported by the Task Manager; nil when unknown.
	ExitCode *int
	// ErrorSummary is the logged failure summary (error_summary /
	// error_message on the job).
	ErrorSummary string
	// OOM reports whether the workload was OOM-killed.
	OOM bool
}

// Error implements the error interface.
func (e *WorkloadFailedError) Error() string {
	msg := fmt.Sprintf("solti: workload %q failed", e.Name)
	if e.ExitCode != nil {
		msg += fmt.Sprintf(" with exit code %d", *e.ExitCode)
	}
	if e.OOM {
		msg += " (OOM killed)"
	}
	return msg
}

// TimeoutError is returned by [Job.WaitUntilComplete] when the client-side
// wait timeout elapses before the job reaches a terminal state.
type TimeoutError struct {
	// Name of the job that timed out.
	Name string
	// LastStatus seen before the deadline.
	LastStatus string
	// Timeout is the configured wait timeout.
	Timeout time.Duration
}

// Error implements the error interface.
func (e *TimeoutError) Error() string {
	return fmt.Sprintf("solti: job %q did not complete within %s (last status: %s)",
		e.Name, e.Timeout, statusOrNone(e.LastStatus))
}

func statusOrNone(status string) string {
	if status == "" {
		return "none"
	}
	return status
}

// urlEscapePath escapes a path segment (job/cronjob names are slugs, but the
// cronjob run-history endpoint accepts arbitrary identifiers).
func urlEscapePath(segment string) string {
	return url.PathEscape(segment)
}
