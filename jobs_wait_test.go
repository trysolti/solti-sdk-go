package solti_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	solti "github.com/trysolti/solti-sdk-go"
)

// waitAPI serves scripted job GET responses per call; other calls (cancel)
// are recorded.
func waitAPI(t *testing.T, statuses []string, jobFixture map[string]any) (*solti.Client, *[]*recordedRequest, *int) {
	t.Helper()
	call := 0
	client, calls := newTestClient(t, func(callCount int, req *recordedRequest) (int, http.Header, any) {
		if req.Method == http.MethodPost && req.Path == "/jobs" {
			return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/create.response.json"))
		}
		if strings.HasSuffix(req.Path, "/cancel") {
			return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/cancel.response.json"))
		}
		index := call
		call++
		if index >= len(statuses) {
			index = len(statuses) - 1
		}
		body := map[string]any{}
		for key, value := range jobFixture {
			body[key] = value
		}
		body["status"] = statuses[index]
		return http.StatusOK, nil, body
	})
	return client, calls, &call
}

func TestWaitUntilCompletesOnSucceeded(t *testing.T) {
	statuses := []string{"queued", "booting", "running", "succeeded"}
	client, _, _ := waitAPI(t, statuses, mustDecode(t, fixture(t, "jobs/get.response.json")))

	job, err := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	requireNoError(t, err)

	seen := []string{}
	final, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{
		PollInterval: time.Millisecond,
		OnProgress:   func(j *solti.Job) { seen = append(seen, j.Status) },
	})
	requireNoError(t, err)
	if final.Status != "succeeded" {
		t.Errorf("final status: %q", final.Status)
	}
	if len(seen) != 4 || seen[0] != "queued" || seen[3] != "succeeded" {
		t.Errorf("progress sequence: %v", seen)
	}
}

func TestWaitUntilCompleteWorkloadFailed(t *testing.T) {
	statuses := []string{"queued", "failed"}
	body := mustDecode(t, fixture(t, "jobs/get.response.json"))
	body["error_summary"] = "exit code 137 (OOM)"
	body["exit_code"] = 137
	body["oom_killed"] = true
	client, _, _ := waitAPI(t, statuses, body)

	job, _ := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	_, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{PollInterval: time.Millisecond})
	if err == nil {
		t.Fatal("expected WorkloadFailedError")
	}
	var failed *solti.WorkloadFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("expected *WorkloadFailedError, got %T", err)
	}
	if failed.ExitCode == nil || *failed.ExitCode != 137 || !failed.OOM {
		t.Errorf("failed error: %+v", failed)
	}
	if failed.ErrorSummary != "exit code 137 (OOM)" {
		t.Errorf("summary: %q", failed.ErrorSummary)
	}
}

func TestWaitUntilCompleteOOMAlternateKey(t *testing.T) {
	statuses := []string{"failed"}
	body := map[string]any{"id": "x", "name": "j", "status": "failed", "exit_code": 1, "oom": true}
	client, _, _ := waitAPI(t, statuses, body)

	job, _ := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	_, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{PollInterval: time.Millisecond})
	var failed *solti.WorkloadFailedError
	if !errors.As(err, &failed) || !failed.OOM {
		t.Fatalf("oom flag via `oom` key not detected: %v", err)
	}
}

func TestWaitUntilCompleteSucceededWithZeroExit(t *testing.T) {
	statuses := []string{"succeeded"}
	body := map[string]any{"id": "x", "name": "j", "status": "succeeded", "exit_code": 0}
	client, _, _ := waitAPI(t, statuses, body)

	job, _ := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	final, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{PollInterval: time.Millisecond})
	requireNoError(t, err)
	if final.Status != "succeeded" {
		t.Errorf("status: %q", final.Status)
	}
}

func TestWaitUntilCompleteTimeout(t *testing.T) {
	statuses := []string{"running"}
	client, calls, _ := waitAPI(t, statuses, mustDecode(t, fixture(t, "jobs/get.response.json")))

	job, _ := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	_, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{
		PollInterval: 5 * time.Millisecond,
		Timeout:      50 * time.Millisecond,
	})
	var timeout *solti.TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("expected *TimeoutError, got %v", err)
	}
	if timeout.LastStatus != "running" {
		t.Errorf("last status: %q", timeout.LastStatus)
	}
	// CancelOnTimeout not set: no cancel call.
	for _, recorded := range *calls {
		if strings.HasSuffix(recorded.Path, "/cancel") {
			t.Error("cancel must not fire without CancelOnTimeout")
		}
	}
}

func TestWaitUntilCompleteCancelOnTimeout(t *testing.T) {
	statuses := []string{"running"}
	client, calls, _ := waitAPI(t, statuses, mustDecode(t, fixture(t, "jobs/get.response.json")))

	job, _ := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	_, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{
		PollInterval:    5 * time.Millisecond,
		Timeout:         50 * time.Millisecond,
		CancelOnTimeout: true,
	})
	var timeout *solti.TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("expected *TimeoutError, got %v", err)
	}
	cancelled := false
	for _, recorded := range *calls {
		if strings.HasSuffix(recorded.Path, "/cancel") {
			cancelled = true
		}
	}
	if !cancelled {
		t.Error("CancelOnTimeout must cancel the job")
	}
}

func TestWaitUntilCompleteContextCancel(t *testing.T) {
	statuses := []string{"running"}
	client, _, _ := waitAPI(t, statuses, mustDecode(t, fixture(t, "jobs/get.response.json")))
	job, _ := client.Jobs.Create(context.Background(), &solti.JobCreateInput{Image: "alpine"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := job.WaitUntilComplete(ctx, &solti.WaitOptions{PollInterval: 5 * time.Millisecond}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline, got %v", err)
	}
}

func TestUnboundJobCannotWait(t *testing.T) {
	job := &solti.Job{}
	if _, err := job.WaitUntilComplete(context.Background(), nil); err == nil {
		t.Fatal("expected error for unbound job")
	}
}
