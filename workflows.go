package solti

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// WorkflowCreateInput is the POST /1/workflows payload. Templates pass
// through to the API, which owns full template validation and the 50-node
// budget.
type WorkflowCreateInput struct {
	// Name is an optional unique workflow name (slug format; 409 on
	// duplicate). Ignored when NamePrefix is set... Name wins.
	Name string `json:"name,omitempty"`
	// NamePrefix generates "<prefix>-<random suffix>".
	NamePrefix string `json:"namePrefix,omitempty"`
	// Templates is the non-empty DAG node list.
	Templates []WorkflowTemplate `json:"templates"`
}

// WorkflowNode is one node job of a workflow (live projection of the jobs
// row from GET /1/workflows/{id}).
type WorkflowNode struct {
	JobID         string   `json:"job_id"`
	Name          string   `json:"name"`
	DependsOn     []string `json:"depends_on"`
	Status        string   `json:"status"`
	VMStatus      string   `json:"vm_status"`
	ErrorMessage  string   `json:"error_message"`
	StartedAt     *string  `json:"started_at"`
	EndedAt       *string  `json:"ended_at"`
	EstimatedCost *float64 `json:"estimated_cost"`
	ActualCost    *float64 `json:"actual_cost"`
	OndemandCost  *float64 `json:"ondemand_cost"`
}

// WorkflowNodes parses both wire shapes of the `nodes` key: the detail
// endpoint's live node list and the create response's materialized node map
// (node job name -> {job_id, name}).
type WorkflowNodes []WorkflowNode

// UnmarshalJSON accepts a list of nodes or a name-keyed map.
func (n *WorkflowNodes) UnmarshalJSON(data []byte) error {
	var list []WorkflowNode
	if err := json.Unmarshal(data, &list); err == nil {
		*n = list
		return nil
	}
	var mapped map[string]struct {
		JobID string `json:"job_id"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(data, &mapped); err != nil {
		return fmt.Errorf("solti: decode workflow nodes: %w", err)
	}
	out := make(WorkflowNodes, 0, len(mapped))
	for _, node := range mapped {
		out = append(out, WorkflowNode{JobID: node.JobID, Name: node.Name})
	}
	*n = out
	return nil
}

// Workflow is a workflow API response. The create/cancel response's
// `workflow_id` is normalized to ID.
type Workflow struct {
	ID            string
	Name          string
	Status        string
	CronjobName   string
	ErrorMessage  string
	CreatedAt     *string
	UpdatedAt     *string
	EndedAt       *string
	NodeCount     int
	Nodes         WorkflowNodes
	EstimatedCost *float64
	ActualCost    *float64
	OndemandCost  *float64
}

// UnmarshalJSON parses the workflow response (id or workflow_id key).
func (w *Workflow) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string        `json:"id"`
		WorkflowID    string        `json:"workflow_id"`
		Name          string        `json:"name"`
		Status        string        `json:"status"`
		CronjobName   *string       `json:"cronjob_name"`
		ErrorMessage  *string       `json:"error_message"`
		CreatedAt     *string       `json:"created_at"`
		UpdatedAt     *string       `json:"updated_at"`
		EndedAt       *string       `json:"ended_at"`
		NodeCount     int           `json:"node_count"`
		Nodes         WorkflowNodes `json:"nodes"`
		EstimatedCost *float64      `json:"estimated_cost"`
		ActualCost    *float64      `json:"actual_cost"`
		OndemandCost  *float64      `json:"ondemand_cost"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("solti: decode workflow: %w", err)
	}
	w.ID = raw.ID
	if w.ID == "" {
		w.ID = raw.WorkflowID
	}
	w.Name = raw.Name
	w.Status = raw.Status
	if raw.CronjobName != nil {
		w.CronjobName = *raw.CronjobName
	}
	if raw.ErrorMessage != nil {
		w.ErrorMessage = *raw.ErrorMessage
	}
	w.CreatedAt = raw.CreatedAt
	w.UpdatedAt = raw.UpdatedAt
	w.EndedAt = raw.EndedAt
	w.NodeCount = raw.NodeCount
	w.Nodes = raw.Nodes
	w.EstimatedCost = raw.EstimatedCost
	w.ActualCost = raw.ActualCost
	w.OndemandCost = raw.OndemandCost
	return nil
}

// WorkflowListOptions filters GET /1/workflows.
type WorkflowListOptions struct {
	// Status filters by workflow status (running/succeeded/failed/cancelled).
	Status string
	// Tag filters workflows carrying a node job with the tag.
	Tag string
	// Label filters by "key:value" entries.
	Label string
	// Limit caps the page size (default 50, max 200).
	Limit int
	// Offset skips items.
	Offset int
}

func (o *WorkflowListOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	if o.Status != "" {
		query.Set("status", o.Status)
	}
	if o.Tag != "" {
		query.Set("tag", o.Tag)
	}
	if o.Label != "" {
		query.Set("label", o.Label)
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		query.Set("offset", strconv.Itoa(o.Offset))
	}
	return query
}

// WorkflowList is the GET /1/workflows envelope.
type WorkflowList struct {
	Workflows []*Workflow `json:"workflows"`
	Total     int         `json:"total"`
	Offset    int         `json:"offset"`
	Limit     int         `json:"limit"`
}

// WorkflowsResource is the /1/workflows namespace.
type WorkflowsResource struct {
	client *Client
}

// Create submits a DAG workflow (POST /1/workflows). Templates must be
// non-empty.
func (r *WorkflowsResource) Create(ctx context.Context, input *WorkflowCreateInput) (*Workflow, error) {
	if input == nil || len(input.Templates) == 0 {
		return nil, fmt.Errorf("solti: workflows.Create requires input with non-empty Templates")
	}
	body, err := r.client.do(ctx, http.MethodPost, "workflows", nil, input)
	if err != nil {
		return nil, err
	}
	workflow := &Workflow{}
	if err := decodeJSON(body, workflow); err != nil {
		return nil, err
	}
	return workflow, nil
}

// Get fetches workflow state — status, live node jobs and aggregate costs —
// by UUID or unique name (UUID takes precedence).
func (r *WorkflowsResource) Get(ctx context.Context, workflowIDOrName string) (*Workflow, error) {
	body, err := r.client.do(ctx, http.MethodGet, "workflows/"+urlEscapePath(workflowIDOrName), nil, nil)
	if err != nil {
		return nil, err
	}
	workflow := &Workflow{}
	if err := decodeJSON(body, workflow); err != nil {
		return nil, err
	}
	return workflow, nil
}

// List fetches a page of workflows, newest first.
func (r *WorkflowsResource) List(ctx context.Context, opts *WorkflowListOptions) (*WorkflowList, error) {
	body, err := r.client.do(ctx, http.MethodGet, "workflows", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &WorkflowList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	return list, nil
}

// ListForCronjob lists the run history of a workflow-cronjob — the workflows
// it spawned, newest first (GET /1/cronjobs/{idOrName}/workflows).
func (r *WorkflowsResource) ListForCronjob(ctx context.Context, cronjobIDOrName string, opts *WorkflowListOptions) (*WorkflowList, error) {
	body, err := r.client.do(ctx, http.MethodGet,
		"cronjobs/"+urlEscapePath(cronjobIDOrName)+"/workflows", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &WorkflowList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	return list, nil
}

// Cancel cancels a running workflow: every non-terminal node job is
// cancelled; succeeded nodes are untouched. Terminal workflows fail with 409.
func (r *WorkflowsResource) Cancel(ctx context.Context, workflowIDOrName string) (*Workflow, error) {
	body, err := r.client.do(ctx, http.MethodPost, "workflows/"+urlEscapePath(workflowIDOrName)+"/cancel", nil, nil)
	if err != nil {
		return nil, err
	}
	workflow := &Workflow{}
	if err := decodeJSON(body, workflow); err != nil {
		return nil, err
	}
	return workflow, nil
}
