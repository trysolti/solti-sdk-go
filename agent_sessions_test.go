package solti_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	solti "github.com/trysolti/solti-sdk-go"
)

// Agent session response matching the api OpenAPI 0.7.0 AgentSession schema
// (snake_case wire keys verbatim).
const agentSessionJSON = `{
	"id": "0193d1a0-1111-7e3a-9b1c-2d4f6a8b0c1d",
	"organization_id": "org-1",
	"project_id": "proj-test",
	"name": "fix-the-flaky-test",
	"status": "ready",
	"termination_reason": null,
	"model": "jev/auto",
	"image_tag": "1.4.0",
	"resources": {"cpu": 2, "memory": "8Gi"},
	"volumes": {"autoManaged": true, "connection": null},
	"idle_timeout_seconds": 900,
	"max_lifetime_seconds": 86400,
	"created_by": "user@example.com",
	"created_at": "2026-12-07T12:00:00Z",
	"updated_at": "2026-12-07T12:03:00Z",
	"started_at": "2026-12-07T12:02:41Z",
	"last_activity_at": "2026-12-07T12:05:00Z",
	"idle_deadline_at": "2026-12-07T12:20:00Z",
	"ended_at": null,
	"error_message": null,
	"job_id": "0193d1a0-2222-7e3a-9b1c-2d4f6a8b0c1d",
	"metrics_url": "/1/agent-sessions/fix-the-flaky-test/metrics",
	"logs_url": "/1/agent-sessions/fix-the-flaky-test/logs"
}`

func TestCreateAgentSession(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, jsonRaw(t, agentSessionJSON)
	})
	created, err := client.AgentSessions.Create(context.Background(), &solti.AgentSessionCreateInput{
		Name:      "fix-the-flaky-test",
		Model:     "jev/auto",
		Resources: &solti.AgentSessionResources{CPU: 2, Memory: "8Gi"},
		Storage:   "my-r2-bucket",
	})
	requireNoError(t, err)
	req := (*calls)[0]
	if req.Method != http.MethodPost || req.Path != "/agent-sessions" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}
	var body map[string]any
	requireNoError(t, jsonUnmarshal(req.Body, &body))
	want := map[string]any{
		"name":      "fix-the-flaky-test",
		"model":     "jev/auto",
		"resources": map[string]any{"cpu": float64(2), "memory": "8Gi"},
		"storage":   "my-r2-bucket",
	}
	equalJSON(t, "create agent session", want, body)
	if req.ContentType != "application/json" {
		t.Errorf("content type: %q", req.ContentType)
	}

	if created.Status != solti.SessionReady || created.Name != "fix-the-flaky-test" {
		t.Fatalf("unexpected session: %+v", created)
	}
	if created.ID != "0193d1a0-1111-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("id: %q", created.ID)
	}
	if created.TerminationReason != "" {
		t.Errorf("termination_reason should decode empty: %q", created.TerminationReason)
	}
	if created.Resources == nil || created.Resources.CPU != 2 || created.Resources.Memory != "8Gi" {
		t.Errorf("resources: %+v", created.Resources)
	}
	if created.Volumes == nil || !created.Volumes.AutoManaged || created.Volumes.Connection != "" {
		t.Errorf("volumes (autoManaged wire key): %+v", created.Volumes)
	}
	if created.IdleTimeoutSeconds != 900 || created.MaxLifetimeSeconds != 86400 {
		t.Errorf("bounds: %d %d", created.IdleTimeoutSeconds, created.MaxLifetimeSeconds)
	}
	if created.StartedAt == nil || !created.StartedAt.Equal(time.Date(2026, 12, 7, 12, 2, 41, 0, time.UTC)) {
		t.Errorf("started_at: %v", created.StartedAt)
	}
	if created.EndedAt != nil || created.ErrorMessage != nil {
		t.Errorf("active session should carry no end/error: %v %v", created.EndedAt, created.ErrorMessage)
	}
	if created.JobID != "0193d1a0-2222-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("job_id: %q", created.JobID)
	}
}

func TestCreateAgentSessionDefaultsOmitFields(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, jsonRaw(t, agentSessionJSON)
	})
	// A nil input uses every default; no optional field may appear on the wire.
	if _, err := client.AgentSessions.Create(context.Background(), nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if string((*calls)[0].Body) != "{}" {
		t.Errorf("empty create payload: %s", (*calls)[0].Body)
	}
}

func TestCreateAgentSessionGateAndCollisionErrors(t *testing.T) {
	envelope := func(code, message string) map[string]any {
		return map[string]any{"error": map[string]any{"code": code, "message": message}}
	}
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusUnprocessableEntity, nil, envelope("model_credentials_missing", "No model-provider connection configured.")
	})
	_, err := client.AgentSessions.Create(context.Background(), nil)
	if !errors.Is(err, solti.ErrValidation) {
		t.Fatalf("expected validation error: %v", err)
	}
	if !strings.Contains(err.Error(), "No model-provider connection") {
		t.Errorf("nested error envelope message not extracted: %v", err)
	}

	client, _ = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusConflict, nil, envelope("duplicate_name", "name already exists")
	})
	_, err = client.AgentSessions.Create(context.Background(), &solti.AgentSessionCreateInput{Name: "dup"})
	if !errors.Is(err, solti.ErrConflict) || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("409: %v", err)
	}
}

func TestListAndGetAgentSessions(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, map[string]any{
			"items": []any{json.RawMessage(agentSessionJSON)},
			"total": 1, "offset": 0, "limit": 50,
		}
	})
	list, err := client.AgentSessions.List(context.Background(), &solti.AgentSessionListOptions{
		Status: solti.SessionReady, Limit: 10, Offset: 5,
	})
	requireNoError(t, err)
	req := (*calls)[0]
	if req.Method != http.MethodGet || req.Path != "/agent-sessions" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}
	if !strings.Contains(req.Query, "status=ready") || !strings.Contains(req.Query, "limit=10") || !strings.Contains(req.Query, "offset=5") {
		t.Errorf("query: %s", req.Query)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].Status != solti.SessionReady {
		t.Fatalf("unexpected list: %+v", list)
	}

	client, calls = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/agent-sessions/fix-the-flaky-test" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, jsonRaw(t, agentSessionJSON)
	})
	session, err := client.AgentSessions.Get(context.Background(), "fix-the-flaky-test")
	requireNoError(t, err)
	if session.ID != "0193d1a0-1111-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("get: %+v", session)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls: %d", len(*calls))
	}
}

func TestSendMessageAgentSession(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusAccepted, nil, map[string]any{"seq": 7, "status": "accepted"}
	})
	accepted, err := client.AgentSessions.SendMessage(context.Background(), "fix-the-flaky-test", "fix the flaky test")
	requireNoError(t, err)
	req := (*calls)[0]
	if req.Method != http.MethodPost || req.Path != "/agent-sessions/fix-the-flaky-test/messages" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}
	equalJSON(t, "send message", map[string]any{"text": "fix the flaky test"}, mustDecode(t, req.Body))
	if accepted.Seq != 7 || accepted.Status != "accepted" {
		t.Errorf("accepted: %+v", accepted)
	}

	if _, err := client.AgentSessions.SendMessage(context.Background(), "s", ""); err == nil {
		t.Error("empty text must be rejected client-side")
	}
}

func TestSendMessageTerminalAndTunnelDown(t *testing.T) {
	envelope := map[string]any{"error": map[string]any{"code": "session_terminal", "message": "Session is terminal"}}
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusConflict, nil, envelope
	})
	if _, err := client.AgentSessions.SendMessage(context.Background(), "s", "hi"); !errors.Is(err, solti.ErrConflict) {
		t.Errorf("terminal 409: %v", err)
	}

	header := http.Header{}
	header.Set("Retry-After", "5")
	client, _ = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusServiceUnavailable, header,
			map[string]any{"error": map[string]any{"code": "session_unreachable", "message": "gateway tunnel down"}}
	})
	_, err := client.AgentSessions.SendMessage(context.Background(), "s", "hi")
	if err == nil {
		t.Fatal("expected 503 error")
	}
	var soltiErr *solti.Error
	if !errors.As(err, &soltiErr) {
		t.Fatalf("not a *solti.Error: %T", err)
	}
	if soltiErr.Status != http.StatusServiceUnavailable || soltiErr.Kind != solti.UnknownKind {
		t.Errorf("503 should stay unclassified: kind %d status %d", soltiErr.Kind, soltiErr.Status)
	}
	if !strings.Contains(soltiErr.Message, "gateway tunnel down") {
		t.Errorf("nested error envelope message not extracted: %q", soltiErr.Message)
	}
	if got := soltiErr.Header.Get("Retry-After"); got != "5" {
		t.Errorf("Retry-After header: %q", got)
	}
}

func TestHistoryAgentSession(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/agent-sessions/sess-1/messages" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, map[string]any{
			"items": []any{
				map[string]any{
					"seq":       1,
					"role":      "user",
					"content":   map[string]any{"text": "hi"},
					"usage":     nil,
					"createdAt": "2026-12-07T12:04:00Z",
				},
				map[string]any{
					"seq":       2,
					"role":      "assistant",
					"content":   map[string]any{"text": "hello"},
					"usage":     map[string]any{"inputTokens": 12, "outputTokens": 34},
					"createdAt": "2026-12-07T12:04:05Z",
				},
			},
			"nextFromSeq": 2,
			"hasMore":     true,
		}
	})
	page, err := client.AgentSessions.History(context.Background(), "sess-1", &solti.AgentSessionHistoryOptions{FromSeq: 5, Limit: 100})
	requireNoError(t, err)
	req := (*calls)[0]
	// Wire query keys are camelCase (api `fromSeq`); zero values are omitted
	// (the API default cursor is 0).
	if !strings.Contains(req.Query, "fromSeq=5") || !strings.Contains(req.Query, "limit=100") {
		t.Errorf("query: %s", req.Query)
	}
	if len(page.Items) != 2 || page.NextFromSeq != 2 || !page.HasMore {
		t.Fatalf("unexpected page: %+v", page)
	}
	if page.Items[0].Role != "user" || page.Items[0].Usage != nil {
		t.Errorf("item 0: %+v", page.Items[0])
	}
	if page.Items[0].CreatedAt == nil || !page.Items[0].CreatedAt.Equal(time.Date(2026, 12, 7, 12, 4, 0, 0, time.UTC)) {
		t.Errorf("createdAt (chat.jsonl contract wire key): %v", page.Items[0].CreatedAt)
	}
	if page.Items[1].Usage["outputTokens"] != float64(34) {
		t.Errorf("item 1 usage: %+v", page.Items[1].Usage)
	}
}

func TestStopAndDeleteAgentSession(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusAccepted, nil, map[string]any{"status": "terminating"}
	})
	response, err := client.AgentSessions.Stop(context.Background(), "sess-1")
	requireNoError(t, err)
	req := (*calls)[0]
	if req.Method != http.MethodPost || req.Path != "/agent-sessions/sess-1/stop" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}
	if response.Status != "terminating" {
		t.Errorf("stop response: %+v", response)
	}

	client, _ = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusConflict, nil,
			map[string]any{"error": map[string]any{"code": "already_terminal", "message": "Session is already terminal"}}
	})
	if _, err := client.AgentSessions.Stop(context.Background(), "sess-1"); !errors.Is(err, solti.ErrConflict) {
		t.Errorf("stop 409: %v", err)
	}

	client, calls = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusNoContent, nil, nil
	})
	requireNoError(t, client.AgentSessions.Delete(context.Background(), "sess-1"))
	req = (*calls)[0]
	if req.Method != http.MethodDelete || req.Path != "/agent-sessions/sess-1" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}

	client, _ = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusConflict, nil,
			map[string]any{"error": map[string]any{"code": "not_terminal", "message": "stop it before deleting"}}
	})
	if err := client.AgentSessions.Delete(context.Background(), "sess-1"); !errors.Is(err, solti.ErrConflict) {
		t.Errorf("delete 409: %v", err)
	}
}

func TestUsageAgentSession(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/agent-sessions/sess-1/usage" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, map[string]any{
			"run_minutes":          42,
			"vm_allocated_seconds": 2520,
			"estimated_cost":       0.11,
			"actual_cost":          0.63,
			"instanceClass":        "e2-medium",
			"storage_gb_month":     0.02,
		}
	})
	usage, err := client.AgentSessions.Usage(context.Background(), "sess-1")
	requireNoError(t, err)
	if usage.RunMinutes != 42 || usage.VMAllocatedSeconds != 2520 {
		t.Errorf("usage: %+v", usage)
	}
	if usage.EstimatedCost == nil || *usage.EstimatedCost != 0.11 || usage.ActualCost == nil || *usage.ActualCost != 0.63 {
		t.Errorf("costs: %v %v", usage.EstimatedCost, usage.ActualCost)
	}
	// Documented camelCase exception (instanceClass).
	if usage.InstanceClass != "e2-medium" {
		t.Errorf("instanceClass: %q", usage.InstanceClass)
	}
	if usage.StorageGBMonth != 0.02 {
		t.Errorf("storage_gb_month: %v", usage.StorageGBMonth)
	}
	if len(*calls) != 1 {
		t.Errorf("calls: %d", len(*calls))
	}
}

func TestMetricsAgentSession(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/agent-sessions/sess-1/metrics" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, map[string]any{
			"jobId": "0193d1a0-2222-7e3a-9b1c-2d4f6a8b0c1d",
			"points": []any{
				map[string]any{"ts": "2026-12-07T12:03:00Z", "cpuPercent": 12.5, "memBytes": 1048576},
				map[string]any{
					"ts": "2026-12-07T12:04:00Z", "cpuPercent": 40.0, "memBytes": 2097152,
					"gpuPercent": 88.0, "gpuMemBytes": 8589934592,
				},
			},
		}
	})
	metrics, err := client.AgentSessions.Metrics(context.Background(), "sess-1")
	requireNoError(t, err)
	if metrics.JobID != "0193d1a0-2222-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("jobId: %q", metrics.JobID)
	}
	if len(metrics.Points) != 2 {
		t.Fatalf("points: %d", len(metrics.Points))
	}
	first := metrics.Points[0]
	if first.CPUPercent != 12.5 || first.MemBytes != 1048576 {
		t.Errorf("point 0: %+v", first)
	}
	if first.GPUPercent != nil || first.GPUMemBytes != nil {
		t.Errorf("GPU-less sample must carry no gpu pair: %+v", first)
	}
	if metrics.Points[1].GPUPercent == nil || *metrics.Points[1].GPUPercent != 88.0 {
		t.Errorf("gpu percent: %v", metrics.Points[1].GPUPercent)
	}
	if metrics.Points[1].GPUMemBytes == nil || *metrics.Points[1].GPUMemBytes != 8589934592 {
		t.Errorf("gpu mem bytes: %v", metrics.Points[1].GPUMemBytes)
	}
}

func TestLogsAgentSession(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/agent-sessions/sess-1/logs" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, map[string]any{
			"jobId": "0193d1a0-2222-7e3a-9b1c-2d4f6a8b0c1d",
			"objects": []any{
				map[string]any{"seq": 1, "bytes": 128, "content": "session server booted\n"},
			},
			"lastSeq": 1,
		}
	})
	logs, err := client.AgentSessions.Logs(context.Background(), "sess-1", &solti.AgentSessionLogsOptions{FromSeq: 2, Limit: 20})
	requireNoError(t, err)
	req := (*calls)[0]
	if !strings.Contains(req.Query, "fromSeq=2") || !strings.Contains(req.Query, "limit=20") {
		t.Errorf("query: %s", req.Query)
	}
	if logs.JobID != "0193d1a0-2222-7e3a-9b1c-2d4f6a8b0c1d" || logs.LastSeq != 1 {
		t.Errorf("logs: %+v", logs)
	}
	if len(logs.Objects) != 1 || logs.Objects[0].Seq != 1 || logs.Objects[0].Bytes != 128 || logs.Objects[0].Content != "session server booted\n" {
		t.Errorf("objects: %+v", logs.Objects)
	}
}

func TestLogsAgentSessionNoLogsYetAndSinkUnconfigured(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusNotFound, nil,
			map[string]any{"error": map[string]any{"code": "no_logs", "message": "no logs yet"}}
	})
	if _, err := client.AgentSessions.Logs(context.Background(), "sess-1", nil); !errors.Is(err, solti.ErrNotFound) {
		t.Errorf("404 no logs yet: %v", err)
	}

	client, _ = newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusServiceUnavailable, nil,
			map[string]any{"error": map[string]any{"code": "log_sink_unconfigured", "message": "log sink unconfigured"}}
	})
	_, err := client.AgentSessions.Logs(context.Background(), "sess-1", nil)
	var soltiErr *solti.Error
	if !errors.As(err, &soltiErr) || soltiErr.Status != http.StatusServiceUnavailable {
		t.Fatalf("503 sink unconfigured: %v", err)
	}
	if !strings.Contains(soltiErr.Message, "log sink unconfigured") {
		t.Errorf("message: %q", soltiErr.Message)
	}
}

// jsonRaw wraps a raw JSON string as a responder body.
func jsonRaw(t *testing.T, raw string) map[string]any {
	t.Helper()
	return mustDecode(t, []byte(raw))
}
