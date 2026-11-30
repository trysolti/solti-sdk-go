package solti

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// CronjobCreateInput is the POST /1/cronjobs payload (snake_case wire keys).
type CronjobCreateInput struct {
	// Name is the unique cronjob name (required; 409 on duplicate).
	Name string `json:"name"`
	// CronSpec is a UTC crontab expression (e.g. "0 2 * * *").
	CronSpec string `json:"cron_spec"`
	// JobDefinition is the spawned job template; it must not contain a fixed
	// name (each trigger spawns "<cronjob-name>-<UTC timestamp>").
	JobDefinition *JobDefinition `json:"job_definition"`
	// IsActive defaults to true on the API when omitted.
	IsActive *bool `json:"is_active,omitempty"`
}

// CronjobPatchInput is the PATCH /1/cronjobs/{idOrName} payload; nil fields
// keep their stored values.
type CronjobPatchInput struct {
	// CronSpec replaces the schedule when non-nil.
	CronSpec *string `json:"cron_spec,omitempty"`
	// IsActive toggles the cronjob when non-nil.
	IsActive *bool `json:"is_active,omitempty"`
	// JobDefinition replaces the template when non-nil.
	JobDefinition *JobDefinition `json:"job_definition,omitempty"`
}

// Cronjob is a cronjob API response. Exactly one of JobDefinition /
// WorkflowDefinition is set (workflow cronjobs spawn DAG workflows).
type Cronjob struct {
	ID                 string          `json:"id"`
	OrganizationID     string          `json:"organization_id"`
	ProjectID          string          `json:"project_id"`
	Name               string          `json:"name"`
	CronSpec           string          `json:"cron_spec"`
	JobDefinition      json.RawMessage `json:"job_definition"`
	WorkflowDefinition json.RawMessage `json:"workflow_definition"`
	IsActive           bool            `json:"is_active"`
	LastTriggeredAt    *string         `json:"last_triggered_at"`
	CreatedAt          *string         `json:"created_at"`
	UpdatedAt          *string         `json:"updated_at"`
}

// CronjobListOptions filters GET /1/cronjobs.
type CronjobListOptions struct {
	// Type filters by definition kind: "job" (job_definition set) or
	// "workflow" (workflow_definition set); empty = unfiltered.
	Type string
	// Limit caps the page size (default 50, max 200).
	Limit int
	// Offset skips items.
	Offset int
}

func (o *CronjobListOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	if o.Type != "" {
		query.Set("type", o.Type)
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		query.Set("offset", strconv.Itoa(o.Offset))
	}
	return query
}

// CronjobList is the GET /1/cronjobs envelope.
type CronjobList struct {
	Cronjobs []*Cronjob `json:"cronjobs"`
	Total    int        `json:"total"`
	Offset   int        `json:"offset"`
	Limit    int        `json:"limit"`
}

// CronjobsResource is the /1/cronjobs namespace. Every method addressing an
// existing cronjob accepts its UUID or unique name.
type CronjobsResource struct {
	client *Client
}

// Create registers a periodic job definition.
func (r *CronjobsResource) Create(ctx context.Context, input *CronjobCreateInput) (*Cronjob, error) {
	if input == nil || input.Name == "" || input.CronSpec == "" || input.JobDefinition == nil {
		return nil, fmt.Errorf("solti: cronjobs.Create requires Name, CronSpec and JobDefinition")
	}
	body, err := r.client.do(ctx, http.MethodPost, "cronjobs", nil, input)
	if err != nil {
		return nil, err
	}
	cronjob := &Cronjob{}
	if err := decodeJSON(body, cronjob); err != nil {
		return nil, err
	}
	return cronjob, nil
}

// Get fetches a cronjob by UUID or unique name.
func (r *CronjobsResource) Get(ctx context.Context, cronjobIDOrName string) (*Cronjob, error) {
	body, err := r.client.do(ctx, http.MethodGet, "cronjobs/"+urlEscapePath(cronjobIDOrName), nil, nil)
	if err != nil {
		return nil, err
	}
	cronjob := &Cronjob{}
	if err := decodeJSON(body, cronjob); err != nil {
		return nil, err
	}
	return cronjob, nil
}

// List fetches a page of cronjobs (created_at DESC).
func (r *CronjobsResource) List(ctx context.Context, opts *CronjobListOptions) (*CronjobList, error) {
	body, err := r.client.do(ctx, http.MethodGet, "cronjobs", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &CronjobList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	return list, nil
}

// Patch updates cronjob parameters without recreating the resource. nil
// fields in the input keep their stored values; env values that still carry
// the "<redacted>" placeholder keep their stored values server-side.
func (r *CronjobsResource) Patch(ctx context.Context, cronjobIDOrName string, input *CronjobPatchInput) (*Cronjob, error) {
	if input == nil {
		return nil, fmt.Errorf("solti: cronjobs.Patch requires input")
	}
	body, err := r.client.do(ctx, http.MethodPatch, "cronjobs/"+urlEscapePath(cronjobIDOrName), nil, input)
	if err != nil {
		return nil, err
	}
	cronjob := &Cronjob{}
	if err := decodeJSON(body, cronjob); err != nil {
		return nil, err
	}
	return cronjob, nil
}

// Update is an alias for Patch (TS/Python parity).
func (r *CronjobsResource) Update(ctx context.Context, cronjobIDOrName string, input *CronjobPatchInput) (*Cronjob, error) {
	return r.Patch(ctx, cronjobIDOrName, input)
}

// Delete removes a cronjob. Scheduled jobs already spawned are unaffected.
func (r *CronjobsResource) Delete(ctx context.Context, cronjobIDOrName string) error {
	_, err := r.client.do(ctx, http.MethodDelete, "cronjobs/"+urlEscapePath(cronjobIDOrName), nil, nil)
	return err
}
