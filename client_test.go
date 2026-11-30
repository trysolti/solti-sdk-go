package solti_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	solti "github.com/trysolti/solti-sdk-go"
)

func jsonMarshal(v any) ([]byte, error)      { return json.Marshal(v) }
func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func TestNewClientRequiresAPIKey(t *testing.T) {
	t.Setenv("SOLTI_API_KEY", "")
	if _, err := solti.NewClient(); err == nil {
		t.Fatal("expected error without API key")
	} else if !strings.Contains(err.Error(), "SOLTI_API_KEY") {
		t.Errorf("error should mention SOLTI_API_KEY: %v", err)
	}
}

func TestClientEnvFallbacks(t *testing.T) {
	t.Setenv("SOLTI_API_KEY", "sk_env_key")
	t.Setenv("SOLTI_PROJECT_ID", "proj-env")
	t.Setenv("SOLTI_API_URL", "https://example.com/api")
	client, err := solti.NewClient()
	requireNoError(t, err)
	if client.APIKey() != "sk_env_key" || client.ProjectID() != "proj-env" || client.BaseURL() != "https://example.com/api" {
		t.Errorf("env fallbacks: %q %q %q", client.APIKey(), client.ProjectID(), client.BaseURL())
	}
}

func TestClientOptionsWinOverEnv(t *testing.T) {
	t.Setenv("SOLTI_API_KEY", "sk_env_key")
	client, err := solti.NewClient(solti.WithAPIKey("sk_option_key"), solti.WithBaseURL("https://option.example.com/1/"))
	requireNoError(t, err)
	if client.APIKey() != "sk_option_key" || client.BaseURL() != "https://option.example.com/1" {
		t.Errorf("options should win: %q %q", client.APIKey(), client.BaseURL())
	}
}

func TestRequestHeaders(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, nil
	})
	requireNoError(t, client.Connections.Delete(context.Background(), "some-conn"))
	req := (*calls)[0]
	if req.APIKey != "sk_test_key" {
		t.Errorf("api key header: %q", req.APIKey)
	}
	if req.ProjectID != "proj-test" {
		t.Errorf("project header: %q", req.ProjectID)
	}
}

func TestNoProjectHeaderWhenUnset(t *testing.T) {
	t.Setenv("SOLTI_PROJECT_ID", "")
	t.Setenv("SOLTI_API_KEY", "")
	var got http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client, err := solti.NewClient(solti.WithAPIKey("sk_env"), solti.WithBaseURL(server.URL))
	requireNoError(t, err)
	requireNoError(t, client.Connections.Delete(context.Background(), "c"))
	if got.Get("X-Solti-Project-Id") != "" {
		t.Errorf("project header should be absent, got %q", got.Get("X-Solti-Project-Id"))
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		status   int
		detail   any
		sentinel error
		kindText string
	}{
		{http.StatusUnauthorized, map[string]string{"detail": "Invalid or expired API key"}, solti.ErrAuthentication, "Invalid or expired API key"},
		{http.StatusForbidden, map[string]string{"detail": "Not enough permissions"}, solti.ErrPermissionDenied, "Not enough permissions"},
		{http.StatusNotFound, map[string]string{"detail": "Job not found"}, solti.ErrNotFound, "Job not found"},
		{http.StatusConflict, map[string]string{"detail": "A job with this name already exists"}, solti.ErrConflict, "already exists"},
		{http.StatusUnprocessableEntity, map[string]any{"detail": []any{map[string]any{"loc": []any{"body", "resources", "storage"}, "msg": "Field required", "type": "missing"}}}, solti.ErrValidation, "HTTP 422"},
		{http.StatusInternalServerError, map[string]string{"detail": "boom"}, nil, "boom"},
	}
	for _, testCase := range cases {
		client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
			return testCase.status, nil, testCase.detail
		})
		_, err := client.Jobs.Get(context.Background(), "whatever")
		if err == nil {
			t.Fatalf("status %d: expected error", testCase.status)
		}
		var soltiErr *solti.Error
		if !errors.As(err, &soltiErr) {
			t.Fatalf("status %d: not a *solti.Error: %T", testCase.status, err)
		}
		if soltiErr.Status != testCase.status {
			t.Errorf("status %d: Status=%d", testCase.status, soltiErr.Status)
		}
		if testCase.sentinel != nil && !errors.Is(err, testCase.sentinel) {
			t.Errorf("status %d: errors.Is(%v) failed (kind %d)", testCase.status, testCase.sentinel, soltiErr.Kind)
		}
		if !strings.Contains(err.Error(), testCase.kindText) {
			t.Errorf("status %d: message %q should contain %q", testCase.status, err.Error(), testCase.kindText)
		}
	}
}

func TestErrorBodyUsesDetailList(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusUnprocessableEntity, nil, mustDecode(t, fixture(t, "errors/422.json"))
	})
	_, err := client.Jobs.Get(context.Background(), "whatever")
	if !errors.Is(err, solti.ErrValidation) {
		t.Fatalf("expected validation error: %v", err)
	}
	var soltiErr *solti.Error
	errors.As(err, &soltiErr)
	if !strings.Contains(string(soltiErr.Payload), "quantity_type") {
		t.Errorf("payload should preserve detail entries: %s", soltiErr.Payload)
	}
}

func TestRateLimitRetryOnGET(t *testing.T) {
	attempts := 0
	start := time.Now()
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		attempts++
		if attempts <= 2 {
			header := http.Header{}
			header.Set("Retry-After", "0")
			header.Set("X-RateLimit-Remaining", "0")
			return http.StatusTooManyRequests, header, mustDecode(t, fixture(t, "errors/429.json"))
		}
		return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/get.response.json"))
	})
	job, err := client.Jobs.Get(context.Background(), "train-epoch-x7k9")
	requireNoError(t, err)
	if job.Name != "train-epoch-x7k9" {
		t.Errorf("job after retry: %+v", job)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("Retry-After: 0 should not sleep long")
	}
}

func TestRateLimitMutationFailsImmediately(t *testing.T) {
	attempts := 0
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		attempts++
		header := http.Header{}
		header.Set("Retry-After", "1")
		header.Set("X-RateLimit-Limit", "100")
		return http.StatusTooManyRequests, header, mustDecode(t, fixture(t, "errors/429.json"))
	})
	_, err := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	if !errors.Is(err, solti.ErrRateLimit) {
		t.Fatalf("expected rate limit error: %v", err)
	}
	var soltiErr *solti.Error
	errors.As(err, &soltiErr)
	if soltiErr.RetryAfter != time.Second {
		t.Errorf("RetryAfter: %s", soltiErr.RetryAfter)
	}
	if soltiErr.RateLimit.Get("X-RateLimit-Limit") != "100" {
		t.Errorf("rate limit headers: %v", soltiErr.RateLimit)
	}
	if attempts != 1 {
		t.Errorf("mutations must not retry; attempts: %d", attempts)
	}
}

func TestRateLimitRetryExhausted(t *testing.T) {
	attempts := 0
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		attempts++
		header := http.Header{}
		header.Set("Retry-After", "0")
		return http.StatusTooManyRequests, header, nil
	})
	_, err := client.Jobs.Get(context.Background(), "x")
	if !errors.Is(err, solti.ErrRateLimit) {
		t.Fatalf("expected rate limit error: %v", err)
	}
	if attempts != 3 { // initial + 2 retries
		t.Errorf("attempts: %d", attempts)
	}
}

func TestDefaultRetryAfterWhenHeaderMissing(t *testing.T) {
	// Retry-After absent → 5s default, capped at 30s. Verify via the exposed
	// field rather than sleeping through the retry path (mutation → no retry).
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusTooManyRequests, nil, nil
	})
	_, err := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	var soltiErr *solti.Error
	errors.As(err, &soltiErr)
	if soltiErr.RetryAfter != 5*time.Second {
		t.Errorf("default RetryAfter: %s", soltiErr.RetryAfter)
	}
}

func TestContextCancellationPropagates(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		time.Sleep(200 * time.Millisecond)
		return http.StatusOK, nil, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.Connections.List(ctx, nil); err == nil {
		t.Fatal("expected context error")
	}
}
