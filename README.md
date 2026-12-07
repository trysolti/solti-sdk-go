# Solti Go SDK

Official Go client for the [Solti Platform](https://solti.run) — schedule asynchronous
tasks from simple jobs (sending emails, DB maintenance) to complex workloads
(data processing, ML/GPU training) without managing any infrastructure.

```
go get github.com/trysolti/solti-sdk-go
```

Requires Go 1.24+. Zero external dependencies (stdlib only).

## Quickstart

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/trysolti/solti-sdk-go"
)

func main() {
	client, err := solti.NewClient(
		solti.WithAPIKey("sk_live_..."),          // or set SOLTI_API_KEY
		solti.WithProjectID("proj-38749-db30"),   // or set SOLTI_PROJECT_ID
	)
	if err != nil {
		log.Fatal(err)
	}

	job, err := client.Jobs.Create(context.Background(), &solti.JobCreateInput{
		NamePrefix: "train-epoch-",
		Image:      "pytorch/pytorch:2.2.1-cuda12.1-cudnn8-runtime",
		Command:    []string{"python3"},
		Args:       []string{"train.py", "--epochs", "50"},
		Env:        map[string]string{"MODEL_EXPORT_DIR": "/mnt/s3/models"},
		Volumes: map[string]solti.VolumeMount{
			"datasets": {Bucket: "ml-training-artifacts", MountPath: "/mnt/s3", Prefix: "checkpoints"},
		},
		Resources: &solti.JobResources{CPU: 8, Memory: "32Gi", GPU: &solti.GPURequest{VRAM: "24Gi"}},
		Cloud:     []string{"aws", "gcp"},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("submitted %s (%s)\n", job.Name, job.ID)

	final, err := job.WaitUntilComplete(context.Background(), &solti.WaitOptions{
		Timeout: 2 * time.Hour,
		OnProgress: func(j *solti.Job) {
			fmt.Printf("status: %s\n", j.Status)
		},
	})
	if err != nil {
		var failed *solti.WorkloadFailedError
		if errors.As(err, &failed) {
			log.Fatalf("workload failed: %v (summary: %s)", failed, failed.ErrorSummary)
		}
		log.Fatal(err)
	}
	fmt.Printf("done — actual cost $%.4f\n", *final.ActualCost)
}
```

Configuration precedence: options > `SOLTI_API_KEY` / `SOLTI_API_URL` /
`SOLTI_PROJECT_ID` environment variables > defaults (`https://api.solti.run/1`).
Project scoping goes out as the `X-Solti-Project-Id` header — never use
per-project wildcard hosts (they are not deployed).

## Surfaces

| Namespace | Purpose |
|---|---|
| `client.Jobs` | submit, get, list, cancel, `WaitUntilComplete` |
| `client.Workflows` | DAG workflows (templates, dependencies, `withItems`/`withSequence`), cron run history |
| `client.Cronjobs` | periodic job definitions (UTC crontab), create/get/list/patch/delete |
| `client.Connections` | stored cloud credentials (aws/gcp/azure/r2/github), flat credential wire format |
| `client.Keys` | API key management (admin role; clear-text token shown exactly once) |
| `client.Resources` | discover storages, container repositories, VM pools across connections |
| `client.AgentSessions` | interactive agent sessions (pi on a VM): create/get/list/stop/delete, SendMessage, History, Usage/Metrics/Logs |

## Errors

API failures return `*solti.Error`; check the class with `errors.Is` against
the sentinels, or `errors.As` for the rich type:

```go
var apiErr *solti.Error
if errors.As(err, &apiErr) && errors.Is(err, solti.ErrValidation) {
	fmt.Println(apiErr.Status, string(apiErr.Payload))
}
```

| Sentinel | HTTP | Meaning |
|---|---|---|
| `ErrAuthentication` | 401 | invalid/revoked API key |
| `ErrPermissionDenied` | 403 | role lacks access (e.g. viewer on a write) |
| `ErrNotFound` | 404 | resource does not exist |
| `ErrConflict` | 409 | duplicate unique name / already-terminal workflow |
| `ErrValidation` | 422 | invalid payload (see `Payload` for per-field detail) |
| `ErrRateLimit` | 429 | rate limit — `RetryAfter` + `RateLimitHeaders` exposed |

Idempotent GETs auto-retry on 429 (≤2 attempts) honoring `Retry-After`;
mutations surface `ErrRateLimit` to the caller. `Job.WaitUntilComplete`
returns `*solti.WorkloadFailedError` (exit code / summary / OOM) or
`*solti.TimeoutError` (optionally cancelling via `CancelOnTimeout`).

## Conformance

The SDK's test suite asserts against the canonical fixtures from
[trysolti/sdk-conformance](https://github.com/trysolti/sdk-conformance)
(synced via `scripts/sync-conformance.sh`), keeping the Python, TypeScript,
and Go clients wire-identical.

## Release

Tag a release (the module proxy serves it automatically):

```
git tag v0.1.0 && git push origin v0.1.0
```

The release workflow runs the test suite and publishes a GitHub Release.

## License

[MIT](./LICENSE)
