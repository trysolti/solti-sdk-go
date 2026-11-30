package solti

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// JobCreateInput is the POST /1/jobs payload (camelCase wire keys).
type JobCreateInput struct {
	// Image is the container image URI (required).
	Image string `json:"image"`
	// Name is an optional unique job name (unique per project; duplicate
	// names fail with 409).
	Name string `json:"name,omitempty"`
	// NamePrefix generates a unique name as "<prefix>-<random_suffix>".
	// Ignored when Name is set.
	NamePrefix string `json:"namePrefix,omitempty"`
	// Command overrides the image CMD.
	Command []string `json:"command,omitempty"`
	// Args override the image CMD arguments.
	Args []string `json:"args,omitempty"`
	// Env sets environment variables (write-only; read responses mask
	// values as "<redacted>").
	Env map[string]string `json:"env,omitempty"`
	// Volumes maps volume names to storage mounts.
	Volumes map[string]VolumeMount `json:"volumes,omitempty"`
	// Resources requests compute; omitted means API defaults (cpu 1, 4Gi).
	Resources *JobResources `json:"resources,omitempty"`
	// Cloud constrains the providers ("aws", "gcp", "azure"); nil/empty = any.
	Cloud []string `json:"cloud,omitempty"`
	// Region constrains regions or macro-regions ("americas", "europe",
	// "apac", "africa", "middle-east"); nil/empty = any.
	Region []string `json:"region,omitempty"`
	// MaxRetries is the container retry count inside the VM.
	MaxRetries int `json:"maxRetries,omitempty"`
	// RunAfter schedules the start (Change 090): the job stays queued — no
	// VM, no cost — until this instant, then provisions normally. Must carry
	// a timezone (naive times are rejected 422). Immutable after submission;
	// cancel works while waiting.
	RunAfter *time.Time `json:"runAfter,omitempty"`
	// Labels are free-form key-value metadata.
	Labels map[string]string `json:"labels,omitempty"`
	// Tags are free-form string markers.
	Tags []string `json:"tags,omitempty"`
}

// Job is a workload API response (snake_case wire keys). The create
// response's `job_id` is normalized to ID. Instances returned by the client
// carry an internal handle enabling [Job.WaitUntilComplete].
type Job struct {
	ID     string
	Name   string
	Status string
	// RunAfter is the scheduled start; nil when submitted for immediate run.
	RunAfter *time.Time
	Image    string
	VMStatus string
	// Costs are USD estimates/actuals; nil until reported.
	EstimatedCost *float64
	ActualCost    *float64
	OndemandCost  *float64
	RetryCount    int
	MaxRetries    int
	// ErrorSummary is the failure summary (error_message wire key).
	ErrorSummary string
	// ExitCode is reported on completion; nil while running.
	ExitCode *int
	// OOM / OOMKilled flag an OOM kill (either wire key).
	OOM       *bool
	OOMKilled *bool
	Labels    map[string]string
	Tags      []string
	CreatedAt *time.Time
	StartedAt *time.Time
	EndedAt   *time.Time

	// client backs WaitUntilComplete; set only for jobs obtained via the API.
	client *Client
}

// UnmarshalJSON parses both `id` and the create-response `job_id` key.
func (j *Job) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string            `json:"id"`
		JobID         string            `json:"job_id"`
		Name          string            `json:"name"`
		Status        string            `json:"status"`
		RunAfter      *time.Time        `json:"run_after"`
		Image         string            `json:"image"`
		VMStatus      string            `json:"vm_status"`
		EstimatedCost *float64          `json:"estimated_cost"`
		ActualCost    *float64          `json:"actual_cost"`
		OndemandCost  *float64          `json:"ondemand_cost"`
		RetryCount    int               `json:"retry_count"`
		MaxRetries    int               `json:"max_retries"`
		ErrorMessage  *string           `json:"error_message"`
		ErrorSummary  *string           `json:"error_summary"`
		ExitCode      *int              `json:"exit_code"`
		OOM           *bool             `json:"oom"`
		OOMKilled     *bool             `json:"oom_killed"`
		Labels        map[string]string `json:"labels"`
		Tags          []string          `json:"tags"`
		CreatedAt     *time.Time        `json:"created_at"`
		StartedAt     *time.Time        `json:"started_at"`
		EndedAt       *time.Time        `json:"ended_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("solti: decode job: %w", err)
	}
	j.ID = raw.ID
	if j.ID == "" {
		j.ID = raw.JobID
	}
	j.Name = raw.Name
	j.Status = raw.Status
	j.RunAfter = raw.RunAfter
	j.Image = raw.Image
	j.VMStatus = raw.VMStatus
	j.EstimatedCost = raw.EstimatedCost
	j.ActualCost = raw.ActualCost
	j.OndemandCost = raw.OndemandCost
	j.RetryCount = raw.RetryCount
	j.MaxRetries = raw.MaxRetries
	if raw.ErrorSummary != nil {
		j.ErrorSummary = *raw.ErrorSummary
	} else if raw.ErrorMessage != nil {
		j.ErrorSummary = *raw.ErrorMessage
	}
	j.ExitCode = raw.ExitCode
	j.OOM = raw.OOM
	j.OOMKilled = raw.OOMKilled
	j.Labels = raw.Labels
	j.Tags = raw.Tags
	j.CreatedAt = raw.CreatedAt
	j.StartedAt = raw.StartedAt
	j.EndedAt = raw.EndedAt
	return nil
}

// JobListOptions filters GET /1/jobs.
type JobListOptions struct {
	// Status filters by workload status.
	Status string
	// Name is a case-insensitive contains match on job name or UUID.
	Name string
	// Tag filters by tag (repeatable).
	Tag []string
	// Label filters by "key:value" entries (repeatable).
	Label []string
	// Limit caps the page size (default 50, max 200).
	Limit int
	// Offset skips items.
	Offset int
}

func (o *JobListOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	if o.Status != "" {
		query.Set("status", o.Status)
	}
	if o.Name != "" {
		query.Set("name", o.Name)
	}
	for _, tag := range o.Tag {
		query.Add("tag", tag)
	}
	for _, label := range o.Label {
		query.Add("label", label)
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		query.Set("offset", strconv.Itoa(o.Offset))
	}
	return query
}

// JobList is the GET /1/jobs envelope.
type JobList struct {
	Jobs   []*Job `json:"jobs"`
	Total  int    `json:"total"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// WaitOptions tunes [Job.WaitUntilComplete].
type WaitOptions struct {
	// PollInterval is the delay between status checks (default 10s).
	PollInterval time.Duration
	// Timeout bounds the total wait; zero waits indefinitely.
	Timeout time.Duration
	// CancelOnTimeout cancels the job before returning a TimeoutError.
	CancelOnTimeout bool
	// OnProgress fires whenever the observed status changes.
	OnProgress func(job *Job)
}

// JobsResource is the /1/jobs namespace.
type JobsResource struct {
	client *Client
}

// Create submits a workload (POST /1/jobs).
func (r *JobsResource) Create(ctx context.Context, input *JobCreateInput) (*Job, error) {
	if input == nil || input.Image == "" {
		return nil, fmt.Errorf("solti: jobs.Create requires input with Image")
	}
	body, err := r.client.do(ctx, http.MethodPost, "jobs", nil, input)
	if err != nil {
		return nil, err
	}
	job := &Job{client: r.client}
	if err := decodeJSON(body, job); err != nil {
		return nil, err
	}
	return job, nil
}

// Get fetches job state by UUID or unique name (UUID takes precedence).
func (r *JobsResource) Get(ctx context.Context, jobIDOrName string) (*Job, error) {
	body, err := r.client.do(ctx, http.MethodGet, "jobs/"+urlEscapePath(jobIDOrName), nil, nil)
	if err != nil {
		return nil, err
	}
	job := &Job{client: r.client}
	if err := decodeJSON(body, job); err != nil {
		return nil, err
	}
	return job, nil
}

// List fetches a page of jobs.
func (r *JobsResource) List(ctx context.Context, opts *JobListOptions) (*JobList, error) {
	body, err := r.client.do(ctx, http.MethodGet, "jobs", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &JobList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	for _, job := range list.Jobs {
		if job != nil {
			job.client = r.client
		}
	}
	return list, nil
}

// Cancel cancels a queued, booting, or running job.
func (r *JobsResource) Cancel(ctx context.Context, jobIDOrName string) (*Job, error) {
	body, err := r.client.do(ctx, http.MethodPost, "jobs/"+urlEscapePath(jobIDOrName)+"/cancel", nil, nil)
	if err != nil {
		return nil, err
	}
	job := &Job{client: r.client}
	if err := decodeJSON(body, job); err != nil {
		return nil, err
	}
	return job, nil
}

// WaitUntilComplete polls the job until it reaches a terminal state
// (succeeded/failed/cancelled), returning the final job. A failed job
// (or non-zero exit code) returns a [*WorkloadFailedError]; an exhausted
// Timeout returns a [*TimeoutError]. Cancellation of ctx aborts the wait
// with the context error. Default poll interval: 10s.
func (j *Job) WaitUntilComplete(ctx context.Context, opts *WaitOptions) (*Job, error) {
	if j.client == nil {
		return nil, fmt.Errorf("solti: job is not bound to a client; obtain jobs via Client.Jobs")
	}
	pollInterval := 10 * time.Second
	if opts != nil && opts.PollInterval > 0 {
		pollInterval = opts.PollInterval
	}
	var deadline time.Time
	if opts != nil && opts.Timeout > 0 {
		deadline = time.Now().Add(opts.Timeout)
	}

	var lastStatus string
	for {
		current, err := j.client.Jobs.Get(ctx, j.identifier())
		if err != nil {
			return nil, err
		}
		if opts != nil && opts.OnProgress != nil && current.Status != lastStatus {
			opts.OnProgress(current)
			lastStatus = current.Status
		}
		if terminalStatuses[current.Status] {
			if err := j.failureIfFailed(current); err != nil {
				return current, err
			}
			return current, nil
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			if opts != nil && opts.CancelOnTimeout {
				_, _ = j.client.Jobs.Cancel(ctx, j.identifier())
			}
			return nil, &TimeoutError{Name: current.Name, LastStatus: current.Status, Timeout: opts.Timeout}
		}
		if err := sleepContext(ctx, pollInterval); err != nil {
			return nil, err
		}
	}
}

func (j *Job) identifier() string {
	if j.Name != "" {
		return j.Name
	}
	return j.ID
}

// failureIfFailed converts a terminal failed job into a WorkloadFailedError.
func (j *Job) failureIfFailed(current *Job) error {
	if current.Status != StatusFailed && (current.ExitCode == nil || *current.ExitCode == 0) {
		return nil
	}
	return &WorkloadFailedError{
		Name:         current.Name,
		ExitCode:     current.ExitCode,
		ErrorSummary: current.ErrorSummary,
		OOM:          boolValue(current.OOM) || boolValue(current.OOMKilled),
	}
}

func boolValue(p *bool) bool {
	return p != nil && *p
}
