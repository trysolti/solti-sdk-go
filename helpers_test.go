package solti_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	solti "github.com/trysolti/solti-sdk-go"
)

// fixture reads a synced conformance fixture (testdata/conformance).
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "conformance", name))
	if err != nil {
		t.Fatalf("fixture %s: %v (run scripts/sync-conformance.sh)", name, err)
	}
	return data
}

// fixtureJSON parses a fixture into a generic map for canonical comparison.
func fixtureJSON(t *testing.T, name string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(fixture(t, name), &out); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return out
}

// recordedRequest captures one observed API request.
type recordedRequest struct {
	Method      string
	Path        string
	Query       string
	APIKey      string
	ProjectID   string
	ContentType string
	Body        []byte
	Header      http.Header
}

// newTestClient spins a mock API bound to the responder; every request is
// recorded. The responder returns (status, headers, body) — a nil body means
// an empty response.
func newTestClient(t *testing.T, responder func(call int, req *recordedRequest) (int, http.Header, any)) (*solti.Client, *[]*recordedRequest) {
	t.Helper()
	calls := &[]*recordedRequest{}
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		body, _ := io.ReadAll(r.Body)
		req := &recordedRequest{
			Method:      r.Method,
			Path:        r.URL.Path,
			Query:       r.URL.RawQuery,
			APIKey:      r.Header.Get("X-Solti-Api-Key"),
			ProjectID:   r.Header.Get("X-Solti-Project-Id"),
			ContentType: r.Header.Get("Content-Type"),
			Body:        body,
			Header:      r.Header,
		}
		*calls = append(*calls, req)
		status, header, responseBody := responder(callCount, req)
		for key, values := range header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(status)
		if responseBody != nil {
			switch typed := responseBody.(type) {
			case string:
				_, _ = w.Write([]byte(typed))
			case []byte:
				_, _ = w.Write(typed)
			default:
				_ = json.NewEncoder(w).Encode(typed)
			}
		}
	}))
	t.Cleanup(server.Close)
	client, err := solti.NewClient(
		solti.WithAPIKey("sk_test_key"),
		solti.WithProjectID("proj-test"),
		solti.WithBaseURL(server.URL),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, calls
}

func mustDecode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode: %v (%s)", err, data)
	}
	return out
}

// equalJSON asserts canonical JSON equality (Go marshals map keys sorted, so
// fixture key order never matters) with a readable failure message.
func equalJSON(t *testing.T, name string, want, got any) {
	t.Helper()
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if string(wantJSON) != string(gotJSON) {
		t.Errorf("%s payload mismatch:\nwant: %s\ngot:  %s", name, wantJSON, gotJSON)
	}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
