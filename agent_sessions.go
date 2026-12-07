package solti

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// AgentSessionCreateInput is the POST /1/agent-sessions payload (change 134,
// api OpenAPI 0.7.0). Every field is optional.
type AgentSessionCreateInput struct {
	// Name is an optional unique session name (unique per project; auto
	// "sess-<id8>" when omitted; duplicate names fail 409).
	Name string `json:"name,omitempty"`
	// Model is the pi model id (virtual model via the router); default
	// "jev/auto". BYOK: creation fails 422 model_credentials_missing when
	// the project has no model-provider connection.
	Model string `json:"model,omitempty"`
	// Resources sizes the session VM; nil means API defaults
	// (cpu: 2, memory: "8Gi").
	Resources *AgentSessionResources `json:"resources,omitempty"`
	// Storage names the storage connection backing the workspace volume;
	// empty uses the project's fixed auto-managed `agent-sessions` volume
	// (created on first use, reused when it already exists).
	Storage string `json:"storage,omitempty"`
}

// AgentSessionResources is session instance sizing (jobs `resources`
// convention; API defaults cpu: 2, memory: "8Gi").
type AgentSessionResources struct {
	// CPU in cores (integer on the agent-sessions surface).
	CPU int `json:"cpu,omitempty"`
	// Memory quantity (e.g. "8Gi").
	Memory Quantity `json:"memory,omitempty"`
}

// AgentSessionVolumes is the session's single workspace volume (always
// attached; jobs `volumes` shape): a user storage connection or the
// auto-managed `agent-sessions` volume. The volume persists after session
// exit and deletion.
type AgentSessionVolumes struct {
	// AutoManaged is true when the session uses the project's fixed
	// auto-managed `agent-sessions` volume (per-session
	// .solti-agent/<session-id>/ subarea including a scratch workspace/).
	AutoManaged bool `json:"autoManaged"`
	// Connection is the user-supplied storage connection name backing the
	// workspace volume; empty on auto-managed volumes.
	Connection string `json:"connection"`
}

// AgentSession is an agent session API response (snake_case wire keys; fields
// mirror the agent_sessions table).
type AgentSession struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id"`
	// Name is the unique session name per project (auto "sess-<id8>" when
	// omitted at create).
	Name string `json:"name"`
	// Status is the lifecycle status (strictly monotonic): creating →
	// starting → ready → terminating → terminated; boot failure / VM lost /
	// crash land on failed.
	Status string `json:"status"`
	// TerminationReason is why the session left ready (empty while active).
	// Spot preemption surfaces as "vm_lost" in v1; the zero-balance circuit
	// breaker drains as "insufficient_credits".
	TerminationReason string `json:"termination_reason"`
	Model             string `json:"model"`
	// ImageTag is the first-party session image tag (e.g. "1.4.0").
	ImageTag  string                 `json:"image_tag"`
	Resources *AgentSessionResources `json:"resources"`
	Volumes   *AgentSessionVolumes   `json:"volumes"`
	// IdleTimeoutSeconds is the idle exit timeout (fixed 900 — 15 minutes —
	// in v1).
	IdleTimeoutSeconds int `json:"idle_timeout_seconds"`
	// MaxLifetimeSeconds is the hard lifetime cap (maps to the linked job's
	// timeout watchdog; default 86400).
	MaxLifetimeSeconds int        `json:"max_lifetime_seconds"`
	CreatedBy          string     `json:"created_by"`
	CreatedAt          *time.Time `json:"created_at"`
	UpdatedAt          *time.Time `json:"updated_at"`
	// StartedAt is when the session became ready (nil before the session
	// server registers via the gateway tunnel).
	StartedAt *time.Time `json:"started_at"`
	// LastActivityAt is the later of the last accepted user message and the
	// end of the last agent run; open-but-silent chat windows do not count
	// as activity.
	LastActivityAt *time.Time `json:"last_activity_at"`
	// IdleDeadlineAt is when the idle timeout fires (nil while not ready).
	IdleDeadlineAt *time.Time `json:"idle_deadline_at"`
	// EndedAt is the terminal timestamp (nil while active).
	EndedAt *time.Time `json:"ended_at"`
	// ErrorMessage is failure detail (set on failed).
	ErrorMessage *string `json:"error_message"`
	// JobID is the linked internal job (the session's VM) — sessions are
	// never listed under /1/jobs; observability proxies and metering derive
	// from it.
	JobID string `json:"job_id"`
	// MetricsURL / LogsURL are the proxied observability readers for the
	// session.
	MetricsURL string `json:"metrics_url"`
	LogsURL    string `json:"logs_url"`
}

// ChatMessage is one transcript message (the public chat.jsonl contract:
// seq/role/content/usage/createdAt). The createdAt wire key is camelCase by
// contract — it names the chat.jsonl field.
type ChatMessage struct {
	// Seq is the transcript line number in the session's chat.jsonl
	// (monotonic, single writer); the history cursor.
	Seq int `json:"seq"`
	// Role is the message author: "user" or "assistant".
	Role string `json:"role"`
	// Content is free-form message content (text plus pi message parts).
	Content map[string]any `json:"content"`
	// Usage is display-only token usage (BYOK — recorded, never billed by
	// Solti); nil on user messages.
	Usage map[string]any `json:"usage"`
	// CreatedAt is the message creation timestamp.
	CreatedAt *time.Time `json:"createdAt"`
}

// AgentSessionMessagesPage is the chat history reader response
// (storage-backed seq-cursor paging). The nextFromSeq/hasMore wire keys are
// camelCase, like the observability readers.
type AgentSessionMessagesPage struct {
	// Items are transcript messages with Seq > FromSeq, seq-ascending.
	Items []ChatMessage `json:"items"`
	// NextFromSeq is the cursor for the next page: the highest seq in the
	// returned page (0 when empty); pass it as
	// [AgentSessionHistoryOptions.FromSeq].
	NextFromSeq int `json:"nextFromSeq"`
	// HasMore is true when more messages exist beyond NextFromSeq.
	HasMore bool `json:"hasMore"`
}

// AgentSessionMessageAccepted is the send response (202): the gateway
// delivered the message to the session server, which assigned the transcript
// seq.
type AgentSessionMessageAccepted struct {
	Seq    int    `json:"seq"`
	Status string `json:"status"` // "accepted"
}

// AgentSessionStopResponse is the stop response (202): graceful drain in
// progress (agent run aborted, state synced, then VM teardown).
type AgentSessionStopResponse struct {
	Status string `json:"status"` // "terminating"
}

// AgentSessionLogsEntry is one newline-framed log batch (mirrors the jobs
// log reader entry).
type AgentSessionLogsEntry struct {
	// Seq is the log batch number (monotonically increasing).
	Seq int `json:"seq"`
	// Bytes is the batch size in bytes.
	Bytes int `json:"bytes"`
	// Content is the verbatim newline-framed batch payload.
	Content string `json:"content"`
}

// AgentSessionLogsResponse is the session runtime logs reader response
// (mirrors the jobs logs reader: camelCase jobId/lastSeq observability
// wire).
type AgentSessionLogsResponse struct {
	// JobID is the session's linked internal job whose log stream is
	// proxied.
	JobID string `json:"jobId"`
	// Objects is the page of log batches, seq-ascending.
	Objects []AgentSessionLogsEntry `json:"objects"`
	// LastSeq is the highest seq returned (0 past the end); pass it as
	// [AgentSessionLogsOptions.FromSeq] to continue.
	LastSeq int `json:"lastSeq"`
}

// AgentSessionMetricPoint is one whole-VM metrics sample (mirrors the jobs
// metrics reader point; the GPU pair is present only when the sample has a
// GPU).
type AgentSessionMetricPoint struct {
	// Ts is the sample timestamp (RFC3339).
	Ts *time.Time `json:"ts"`
	// CPUPercent is whole-VM CPU utilization percent.
	CPUPercent float64 `json:"cpuPercent"`
	// MemBytes is whole-VM memory usage in bytes.
	MemBytes int64 `json:"memBytes"`
	// GPUPercent is whole-VM GPU utilization percent; nil for GPU-less
	// samples.
	GPUPercent *float64 `json:"gpuPercent,omitempty"`
	// GPUMemBytes is whole-VM GPU memory usage in bytes; nil for GPU-less
	// samples.
	GPUMemBytes *int64 `json:"gpuMemBytes,omitempty"`
}

// AgentSessionMetricsResponse is the session metrics reader response
// (mirrors the jobs metrics reader: jobId/points with camelCase
// cpuPercent/memBytes/gpuPercent/gpuMemBytes).
type AgentSessionMetricsResponse struct {
	// JobID is the session's linked internal job whose metrics are proxied.
	JobID string `json:"jobId"`
	// Points is the downsampled whole-VM series (at most the most recent
	// 720 points).
	Points []AgentSessionMetricPoint `json:"points"`
}

// AgentSessionUsage is the session usage summary derived from the linked
// internal job (snake_case, with the documented instanceClass camelCase
// exception). LLM tokens are BYOK and never billed by Solti.
type AgentSessionUsage struct {
	// RunMinutes is billed VM run minutes (started→ended, ceil, min 1; idle
	// minutes included for serverless sessions — the per-job queued_job
	// platform fee is skipped for serverless session jobs).
	RunMinutes int `json:"run_minutes"`
	// VMAllocatedSeconds comes from the linked job's teardown accounting.
	VMAllocatedSeconds int `json:"vm_allocated_seconds"`
	// EstimatedCost (Scarcity, at scheduling) / ActualCost (teardown), USD;
	// nil until reported.
	EstimatedCost *float64 `json:"estimated_cost"`
	ActualCost    *float64 `json:"actual_cost"`
	// InstanceClass is the session VM's instance class (documented camelCase
	// response exception, as in the observability readers).
	InstanceClass string `json:"instanceClass"`
	// StorageGBMonth is workspace-volume storage billed through the
	// storage_gb_month meter (auto-managed volumes; user-supplied volumes
	// bill on the customer's own storage account).
	StorageGBMonth float64 `json:"storage_gb_month"`
}

// AgentSessionListOptions filters GET /1/agent-sessions.
type AgentSessionListOptions struct {
	// Status filters by session lifecycle status.
	Status string
	// Limit caps the page size (default 50, max 200).
	Limit int
	// Offset skips items.
	Offset int
}

func (o *AgentSessionListOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	if o.Status != "" {
		query.Set("status", o.Status)
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		query.Set("offset", strconv.Itoa(o.Offset))
	}
	return query
}

// AgentSessionHistoryOptions tunes the chat history reader.
type AgentSessionHistoryOptions struct {
	// FromSeq returns messages with seq greater than this cursor (0 = from
	// the beginning, the API default).
	FromSeq int
	// Limit caps the page size (default 100, max 500).
	Limit int
}

func (o *AgentSessionHistoryOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	// Wire query keys are camelCase (api `fromSeq`).
	if o.FromSeq > 0 {
		query.Set("fromSeq", strconv.Itoa(o.FromSeq))
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	return query
}

// AgentSessionLogsOptions tunes the runtime logs reader.
type AgentSessionLogsOptions struct {
	// FromSeq returns log batches with seq greater than or equal to this
	// cursor (default 1; negative values clamp server-side).
	FromSeq int
	// Limit caps the number of batches (default 20, max 100).
	Limit int
}

func (o *AgentSessionLogsOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	if o.FromSeq > 1 {
		query.Set("fromSeq", strconv.Itoa(o.FromSeq))
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	return query
}

// AgentSessionList is the GET /1/agent-sessions envelope.
type AgentSessionList struct {
	Items  []*AgentSession `json:"items"`
	Total  int             `json:"total"`
	Offset int             `json:"offset"`
	Limit  int             `json:"limit"`
}

// AgentSessionsResource is the /1/agent-sessions namespace (change 134):
// interactive pi coding-agent sessions on Solti VMs. Sessions ride the job
// pipeline (VM provisioning, metering, teardown) but are their own resource;
// they reach `ready` when the in-image session server registers over the
// session gateway and exit after the idle timeout (15 minutes in v1), a
// manual stop, or a failure. Every method addressing an existing session
// accepts its UUID or unique name (UUID precedence).
type AgentSessionsResource struct {
	client *Client
}

// Create opens a session (POST /1/agent-sessions). The session returns in
// `creating` state; the workspace volume is ensured and VM provisioning
// begins immediately. Credits are gated like job submission (402
// insufficient_credits; 409 duplicate name; 422 validation including
// model_credentials_missing; 429 rate limit — sessions share the jobs
// bucket). A nil input uses every default.
func (r *AgentSessionsResource) Create(ctx context.Context, input *AgentSessionCreateInput) (*AgentSession, error) {
	if input == nil {
		input = &AgentSessionCreateInput{}
	}
	body, err := r.client.do(ctx, http.MethodPost, "agent-sessions", nil, input)
	if err != nil {
		return nil, err
	}
	session := &AgentSession{}
	if err := decodeJSON(body, session); err != nil {
		return nil, err
	}
	return session, nil
}

// Get fetches a session's full state (status timeline, idle countdown,
// observability pointers) by UUID or unique name.
func (r *AgentSessionsResource) Get(ctx context.Context, sessionIDOrName string) (*AgentSession, error) {
	body, err := r.client.do(ctx, http.MethodGet, "agent-sessions/"+urlEscapePath(sessionIDOrName), nil, nil)
	if err != nil {
		return nil, err
	}
	session := &AgentSession{}
	if err := decodeJSON(body, session); err != nil {
		return nil, err
	}
	return session, nil
}

// List fetches a page of sessions, newest first.
func (r *AgentSessionsResource) List(ctx context.Context, opts *AgentSessionListOptions) (*AgentSessionList, error) {
	body, err := r.client.do(ctx, http.MethodGet, "agent-sessions", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &AgentSessionList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	return list, nil
}

// Stop requests a graceful stop (POST …/stop): the session moves to
// `terminating`, the agent run is aborted, pi state is synced to the volume,
// and the VM is torn down (`terminated`). Repeating the stop while
// `terminating` is idempotent; 409 when the session is already terminal.
func (r *AgentSessionsResource) Stop(ctx context.Context, sessionIDOrName string) (*AgentSessionStopResponse, error) {
	body, err := r.client.do(ctx, http.MethodPost, "agent-sessions/"+urlEscapePath(sessionIDOrName)+"/stop", nil, nil)
	if err != nil {
		return nil, err
	}
	response := &AgentSessionStopResponse{}
	if err := decodeJSON(body, response); err != nil {
		return nil, err
	}
	return response, nil
}

// Delete hard-deletes a terminal session row and removes the session's
// .solti-agent/<session-id>/ area from its workspace volume (best-effort):
// the whole area (including the scratch workspace/) on the auto-managed
// volume, only the metadata prefix on a user-supplied volume — the volume
// itself always persists. 409 when the session is not terminal: stop it
// first.
func (r *AgentSessionsResource) Delete(ctx context.Context, sessionIDOrName string) error {
	_, err := r.client.do(ctx, http.MethodDelete, "agent-sessions/"+urlEscapePath(sessionIDOrName), nil, nil)
	return err
}

// SendMessage sends a user message (POST …/messages). The message is proxied
// synchronously through the session gateway to the session server on the VM,
// which assigns and returns the transcript seq (202 accepted). Messages sent
// while the session is `starting` are held by the gateway and delivered when
// it becomes `ready`; 409 when the session is terminal; 503 with a
// Retry-After header (surfaced on [*Error].Header) when the gateway tunnel
// is momentarily down — retry after the indicated wait. Streaming replies
// use the gateway WebSocket (docs-site protocol), not this call.
func (r *AgentSessionsResource) SendMessage(ctx context.Context, sessionIDOrName string, text string) (*AgentSessionMessageAccepted, error) {
	if text == "" {
		return nil, fmt.Errorf("solti: agentSessions.SendMessage requires non-empty text")
	}
	payload := struct {
		Text string `json:"text"`
	}{Text: text}
	body, err := r.client.do(ctx, http.MethodPost, "agent-sessions/"+urlEscapePath(sessionIDOrName)+"/messages", nil, payload)
	if err != nil {
		return nil, err
	}
	accepted := &AgentSessionMessageAccepted{}
	if err := decodeJSON(body, accepted); err != nil {
		return nil, err
	}
	return accepted, nil
}

// History reads chat history (GET …/messages): the storage-backed
// seq-cursor reader over the session's chat.jsonl transcript. Items carry
// Seq > FromSeq; NextFromSeq + HasMore drive cursor paging. Exact once the
// session has exited; while live the page may lag by the transcript sync
// window (≤ 30 seconds) — live clients replay over the gateway WebSocket
// instead.
func (r *AgentSessionsResource) History(ctx context.Context, sessionIDOrName string, opts *AgentSessionHistoryOptions) (*AgentSessionMessagesPage, error) {
	body, err := r.client.do(ctx, http.MethodGet, "agent-sessions/"+urlEscapePath(sessionIDOrName)+"/messages", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	page := &AgentSessionMessagesPage{}
	if err := decodeJSON(body, page); err != nil {
		return nil, err
	}
	return page, nil
}

// Usage reads the session usage summary (GET …/usage) derived from the
// linked internal job: billed run_minutes (idle minutes included for
// serverless sessions), VM allocation seconds and costs from the job's
// teardown accounting, the instance class, and workspace-volume storage.
func (r *AgentSessionsResource) Usage(ctx context.Context, sessionIDOrName string) (*AgentSessionUsage, error) {
	body, err := r.client.do(ctx, http.MethodGet, "agent-sessions/"+urlEscapePath(sessionIDOrName)+"/usage", nil, nil)
	if err != nil {
		return nil, err
	}
	usage := &AgentSessionUsage{}
	if err := decodeJSON(body, usage); err != nil {
		return nil, err
	}
	return usage, nil
}

// Metrics reads the session VM metrics series (GET …/metrics) — proxies the
// linked internal job's whole-VM metrics (at most the most recent 720
// points).
func (r *AgentSessionsResource) Metrics(ctx context.Context, sessionIDOrName string) (*AgentSessionMetricsResponse, error) {
	body, err := r.client.do(ctx, http.MethodGet, "agent-sessions/"+urlEscapePath(sessionIDOrName)+"/metrics", nil, nil)
	if err != nil {
		return nil, err
	}
	metrics := &AgentSessionMetricsResponse{}
	if err := decodeJSON(body, metrics); err != nil {
		return nil, err
	}
	return metrics, nil
}

// Logs reads the session server's runtime logs (GET …/logs) — a seq-cursor
// reader over the linked internal job's log stream (same reader pattern as
// jobs: newline-framed batches in Objects, LastSeq continuation cursor;
// default 20, max 100 per page). 404 when nothing has been logged yet; 503
// when the log sink is unconfigured.
func (r *AgentSessionsResource) Logs(ctx context.Context, sessionIDOrName string, opts *AgentSessionLogsOptions) (*AgentSessionLogsResponse, error) {
	body, err := r.client.do(ctx, http.MethodGet, "agent-sessions/"+urlEscapePath(sessionIDOrName)+"/logs", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	logs := &AgentSessionLogsResponse{}
	if err := decodeJSON(body, logs); err != nil {
		return nil, err
	}
	return logs, nil
}
