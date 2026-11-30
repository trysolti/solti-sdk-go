package solti_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	solti "github.com/trysolti/solti-sdk-go"
)

// --- jobs -------------------------------------------------------------------

func TestCreateJobConformance(t *testing.T) {
	want := fixtureJSON(t, "jobs/create.request.json")
	input := &solti.JobCreateInput{
		NamePrefix: "train-epoch-",
		Image:      "pytorch/pytorch:2.2.1-cuda12.1-cudnn8-runtime",
		Command:    []string{"python3"},
		Args:       []string{"train.py", "--epochs", "50"},
		Env:        map[string]string{"TORCH_OMP_NUM_THREADS": "8", "MODEL_EXPORT_DIR": "/mnt/s3/models"},
		Volumes: map[string]solti.VolumeMount{
			"datasets": {
				Bucket:     "ml-training-artifacts",
				MountPath:  "/mnt/s3",
				Connection: "my-aws-s3",
				Prefix:     "checkpoints",
			},
		},
		Resources: &solti.JobResources{
			CPU:     8,
			Memory:  "32Gi",
			Storage: solti.GiB(100),
			GPU:     &solti.GPURequest{VRAM: "24Gi"},
		},
		Cloud:      []string{"aws", "gcp"},
		Region:     []string{"americas"},
		MaxRetries: 3,
		Labels:     map[string]string{"environment": "production", "team": "ml"},
		Tags:       []string{"pytorch", "training", "epoch-50"},
	}
	runAfter := time.Date(2026, 11, 25, 2, 0, 0, 0, time.UTC)
	input.RunAfter = &runAfter

	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/create.response.json"))
	})

	job, err := client.Jobs.Create(context.Background(), input)
	requireNoError(t, err)
	if job == nil || job.Name != "train-epoch-x7k9" || job.Status != "queued" {
		t.Fatalf("unexpected job: %+v", job)
	}
	if job.ID != "0193c7a2-7f42-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("create response job_id not normalized to ID: %q", job.ID)
	}
	if len(*calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(*calls))
	}
	req := (*calls)[0]
	if req.Method != http.MethodPost || req.Path != "/jobs" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}
	equalJSON(t, "create job", want, mustDecode(t, req.Body))
}

func TestGPURequestShorthandMarshaling(t *testing.T) {
	shorthand, err := jsonMarshal(&solti.GPURequest{VRAM: "24Gi"})
	requireNoError(t, err)
	if string(shorthand) != `"24Gi"` {
		t.Errorf("shorthand: got %s", shorthand)
	}
	nested, err := jsonMarshal(&solti.GPURequest{Model: "A100", Count: 2})
	requireNoError(t, err)
	if string(nested) != `{"model":"A100","count":2}` {
		t.Errorf("nested: got %s", nested)
	}
	decoded := &solti.GPURequest{}
	requireNoError(t, jsonUnmarshal([]byte(`"24Gi"`), decoded))
	if decoded.VRAM != "24Gi" || decoded.Model != "" || decoded.Count != 0 {
		t.Errorf("decode shorthand: %+v", decoded)
	}
	requireNoError(t, jsonUnmarshal([]byte(`{"vram":"24Gi","model":"a100","count":4}`), decoded))
	if decoded.VRAM != "24Gi" || decoded.Model != "a100" || decoded.Count != 4 {
		t.Errorf("decode nested: %+v", decoded)
	}
}

func TestGetJobConformance(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/jobs/train-epoch-x7k9" || req.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", req.Method, req.Path)
		}
		return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/get.response.json"))
	})
	job, err := client.Jobs.Get(context.Background(), "train-epoch-x7k9")
	requireNoError(t, err)
	if job.Status != "running" || job.VMStatus != "provisioned" {
		t.Fatalf("unexpected job: %+v", job)
	}
	if job.EstimatedCost == nil || *job.EstimatedCost != 1.24 {
		t.Errorf("estimated_cost: %v", job.EstimatedCost)
	}
	if job.ErrorSummary != "" {
		t.Errorf("error summary should be empty: %q", job.ErrorSummary)
	}
	if len(*calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(*calls))
	}
	if (*calls)[0].ProjectID != "proj-test" || (*calls)[0].APIKey != "sk_test_key" {
		t.Errorf("missing auth/project headers: %+v", (*calls)[0])
	}
}

func TestListJobsConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/list.response.json"))
	})
	list, err := client.Jobs.List(context.Background(), &solti.JobListOptions{
		Status: "succeeded", Name: "train", Tag: []string{"training"}, Label: []string{"team:ml"}, Limit: 50,
	})
	requireNoError(t, err)
	if list.Total != 1 || len(list.Jobs) != 1 {
		t.Fatalf("unexpected list: %+v", list)
	}
	job := list.Jobs[0]
	if job.RunAfter == nil {
		t.Errorf("run_after not parsed")
	}
	if job.ActualCost == nil || *job.ActualCost != 0.009 {
		t.Errorf("actual_cost: %v", job.ActualCost)
	}
}

func TestCancelJobConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "jobs/cancel.response.json"))
	})
	job, err := client.Jobs.Cancel(context.Background(), "0193c7a2-7f42-7e3a-9b1c-2d4f6a8b0c1d")
	requireNoError(t, err)
	if job.Status != "cancelled" {
		t.Errorf("status: %q", job.Status)
	}
}

// --- workflows ---------------------------------------------------------------

func TestCreateWorkflowConformance(t *testing.T) {
	want := fixtureJSON(t, "workflows/create.request.json")
	input := &solti.WorkflowCreateInput{
		NamePrefix: "nightly-etl-",
		Templates: []solti.WorkflowTemplate{
			{
				Name: "extract",
				Job: solti.JobDefinition{
					Image:   "python:3.13-slim",
					Command: []string{"python"},
					Args:    []string{"extract.py"},
				},
			},
			{
				Name: "load",
				Job: solti.JobDefinition{
					Image:     "python:3.13-slim",
					Command:   []string{"python"},
					Args:      []string{"load.py", "--shard", "{{item}}"},
					Resources: &solti.JobResources{CPU: 2, Memory: "8Gi"},
				},
				Dependencies: []string{"extract"},
				WithItems:    []any{float64(1), float64(2), float64(3)},
			},
		},
	}
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "workflows/create.response.json"))
	})
	workflow, err := client.Workflows.Create(context.Background(), input)
	requireNoError(t, err)
	if workflow.ID != "0193c7b0-1111-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("workflow_id not normalized: %q", workflow.ID)
	}
	if len(workflow.Nodes) != 4 {
		t.Fatalf("expected 4 materialized nodes, got %d", len(workflow.Nodes))
	}
	equalJSON(t, "create workflow", want, mustDecode(t, (*calls)[0].Body))
}

func TestGetWorkflowConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "workflows/get.response.json"))
	})
	workflow, err := client.Workflows.Get(context.Background(), "nightly-etl-m2p4")
	requireNoError(t, err)
	if workflow.Status != "failed" || workflow.NodeCount != 4 {
		t.Fatalf("unexpected workflow: %+v", workflow)
	}
	if workflow.Nodes[0].JobID != "0193c7b0-2222-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("node job_id: %q", workflow.Nodes[0].JobID)
	}
}

func TestListWorkflowsConformance(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "workflows/list.response.json"))
	})
	list, err := client.Workflows.List(context.Background(), &solti.WorkflowListOptions{Status: "running", Limit: 50})
	requireNoError(t, err)
	if list.Total != 1 || list.Workflows[0].CronjobName != "nightly-etl" {
		t.Fatalf("unexpected list: %+v", list)
	}
	if !strings.Contains((*calls)[0].Query, "status=running") {
		t.Errorf("query: %s", (*calls)[0].Query)
	}
}

func TestListCronjobWorkflowRuns(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/cronjobs/nightly-etl/workflows" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, mustDecode(t, fixture(t, "workflows/list.response.json"))
	})
	list, err := client.Workflows.ListForCronjob(context.Background(), "nightly-etl", &solti.WorkflowListOptions{Limit: 20})
	requireNoError(t, err)
	if list.Total != 1 {
		t.Fatalf("total: %d", list.Total)
	}
}

// --- cronjobs ----------------------------------------------------------------

func TestCreateCronjobConformance(t *testing.T) {
	want := fixtureJSON(t, "cronjobs/create.request.json")
	active := true
	input := &solti.CronjobCreateInput{
		Name:     "nightly-backup",
		CronSpec: "0 2 * * *",
		JobDefinition: &solti.JobDefinition{
			Image:   "alpine:latest",
			Command: []string{"sh"},
			Args:    []string{"-c", "backup.sh"},
			Env:     map[string]string{"BACKUP_TARGET": "/mnt/s3"},
			Volumes: map[string]solti.VolumeMount{
				"backups": {Bucket: "backup-bucket", MountPath: "/mnt/s3"},
			},
			Resources:  &solti.JobResources{CPU: 1, Memory: "4Gi"},
			Cloud:      []string{"aws"},
			Region:     []string{"us-east-1"},
			MaxRetries: 1,
			Labels:     map[string]string{"team": "infra"},
			Tags:       []string{"backup"},
		},
		IsActive: &active,
	}
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "cronjobs/create.response.json"))
	})
	cronjob, err := client.Cronjobs.Create(context.Background(), input)
	requireNoError(t, err)
	if cronjob.CronSpec != "0 2 * * *" || !cronjob.IsActive {
		t.Fatalf("unexpected cronjob: %+v", cronjob)
	}
	if cronjob.JobDefinition == nil {
		t.Fatal("job_definition not captured")
	}
	equalJSON(t, "create cronjob", want, mustDecode(t, (*calls)[0].Body))
}

func TestPatchCronjobConformance(t *testing.T) {
	want := fixtureJSON(t, "cronjobs/patch.request.json")
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "cronjobs/create.response.json"))
	})
	inactive := false
	_, err := client.Cronjobs.Patch(context.Background(), "nightly-backup", &solti.CronjobPatchInput{IsActive: &inactive})
	requireNoError(t, err)
	equalJSON(t, "patch cronjob", want, mustDecode(t, (*calls)[0].Body))
}

func TestDeleteCronjob(t *testing.T) {
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusNoContent, nil, nil
	})
	requireNoError(t, client.Cronjobs.Delete(context.Background(), "0193c7c0-aaaa-7e3a-9b1c-2d4f6a8b0c1d"))
	if (*calls)[0].Method != http.MethodDelete || (*calls)[0].Path != "/cronjobs/0193c7c0-aaaa-7e3a-9b1c-2d4f6a8b0c1d" {
		t.Errorf("unexpected request %s %s", (*calls)[0].Method, (*calls)[0].Path)
	}
}

// --- connections -------------------------------------------------------------

func TestCreateConnectionConformance(t *testing.T) {
	want := fixtureJSON(t, "connections/create.request.json")
	input := &solti.ConnectionCreateInput{
		Name: "new-s3",
		Type: solti.ConnectionAWS,
		Credentials: &solti.AWSCredentials{
			AccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
			SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			Region:          "us-east-1",
		},
	}
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "connections/create.response.json"))
	})
	connection, err := client.Connections.Create(context.Background(), input)
	requireNoError(t, err)
	if connection.Name != "new-s3" || connection.Type != "aws" {
		t.Fatalf("unexpected connection: %+v", connection)
	}
	if connection.Fields["region"] != "us-east-1" {
		t.Errorf("extra fields: %+v", connection.Fields)
	}
	equalJSON(t, "create connection", want, mustDecode(t, (*calls)[0].Body))
}

func TestListConnectionsConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "connections/list.response.json"))
	})
	list, err := client.Connections.List(context.Background(), nil)
	requireNoError(t, err)
	if list.Total != 2 || len(list.Connections) != 2 {
		t.Fatalf("unexpected list: %+v", list)
	}
	if list.Connections[1].AuthMethod != "github-app" {
		t.Errorf("auth_method: %q", list.Connections[1].AuthMethod)
	}
}

// --- keys --------------------------------------------------------------------

func TestCreateKeyConformance(t *testing.T) {
	want := fixtureJSON(t, "keys/create.request.json")
	client, calls := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "keys/create.response.json"))
	})
	created, err := client.Keys.Create(context.Background(), &solti.KeyCreateInput{Name: "ci-deploy-key", Role: solti.RoleDeveloper})
	requireNoError(t, err)
	// The live wire key is `value`; the token must normalize.
	if created.Token != "solti_sk_fixture_0f1e2d3c4b5a69788796a5b4c3d2e1f0" {
		t.Errorf("token: %q", created.Token)
	}
	equalJSON(t, "create key", want, mustDecode(t, (*calls)[0].Body))
}

// --- resources ---------------------------------------------------------------

func TestListStoragesConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "resources/storages.response.json"))
	})
	items, err := client.Resources.ListStorages(context.Background(), "")
	requireNoError(t, err)
	if len(items) != 2 || items[0].Type != "storage" || items[0].Metadata["region"] != "us-east-1" {
		t.Fatalf("unexpected storages: %+v", items)
	}
}

func TestListRepositoriesConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		return http.StatusOK, nil, mustDecode(t, fixture(t, "resources/repositories.response.json"))
	})
	items, err := client.Resources.ListRepositories(context.Background(), "0193c7e0-cccc-7e3a-9b1c-2d4f6a8b0c1d")
	requireNoError(t, err)
	if len(items) != 1 {
		t.Fatalf("unexpected repositories: %+v", items)
	}
}

func TestListVMPoolsConformance(t *testing.T) {
	client, _ := newTestClient(t, func(call int, req *recordedRequest) (int, http.Header, any) {
		if req.Path != "/resources/virtual-machine-pools" {
			t.Errorf("path: %s", req.Path)
		}
		return http.StatusOK, nil, mustDecode(t, fixture(t, "resources/virtual-machine-pools.response.json"))
	})
	items, err := client.Resources.ListVMPools(context.Background(), "")
	requireNoError(t, err)
	if len(items) != 2 || items[1].ProviderScope != "platform" {
		t.Fatalf("unexpected pools: %+v", items)
	}
}
