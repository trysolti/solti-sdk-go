package solti

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Workload status lifecycle (scheduler spec).
const (
	StatusQueued    = "queued"
	StatusBooting   = "booting"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Workflow status lifecycle.
const (
	WorkflowRunning   = "running"
	WorkflowSucceeded = "succeeded"
	WorkflowFailed    = "failed"
	WorkflowCancelled = "cancelled"
)

// Agent session lifecycle (api `AgentSession.status`, change 134 — strictly
// monotonic).
const (
	SessionCreating    = "creating"
	SessionStarting    = "starting"
	SessionReady       = "ready"
	SessionTerminating = "terminating"
	SessionTerminated  = "terminated"
	SessionFailed      = "failed"
)

// Connection types accepted by Connections.Create.
const (
	ConnectionAWS    = "aws"
	ConnectionGCP    = "gcp"
	ConnectionAzure  = "azure"
	ConnectionR2     = "r2"
	ConnectionGithub = "github"
)

// Key roles accepted by Keys.Create.
const (
	RoleAdmin     = "admin"
	RoleDeveloper = "developer"
	RoleViewer    = "viewer"
)

// terminalStatuses are the workload statuses from which no transition occurs.
var terminalStatuses = map[string]bool{
	StatusSucceeded: true,
	StatusFailed:    true,
	StatusCancelled: true,
}

// Quantity is a resource-quantity string in Kubernetes grammar, e.g. "32Gi"
// or "102400Mi". Helper GiB renders an integer GiB count.
type Quantity string

// GiB renders n as a GiB quantity string (e.g. GiB(100) == "100Gi").
func GiB(n int) Quantity { return Quantity(strconv.Itoa(n) + "Gi") }

// GPURequest is a nested GPU request (resources.gpu). When only VRAM is set,
// it marshals to the scalar shorthand form ("24Gi" == {"vram": "24Gi"}) for
// wire parity with the other SDKs.
type GPURequest struct {
	// VRAM is the minimum aggregate GPU VRAM on NVIDIA GPUs (e.g. "24Gi").
	// Required unless Model is given.
	VRAM Quantity
	// Model is a hard GPU-model constraint (e.g. "A100"; matched
	// case-insensitively). Optional.
	Model string
	// Count is a hard minimum-GPU-count constraint; requires Model. Optional.
	Count int
}

// MarshalJSON renders the scalar shorthand when only VRAM is set, otherwise
// the nested object form.
func (g GPURequest) MarshalJSON() ([]byte, error) {
	if g.Model == "" && g.Count == 0 {
		if g.VRAM == "" {
			return []byte(`null`), nil
		}
		return json.Marshal(string(g.VRAM))
	}
	type nested struct {
		VRAM  Quantity `json:"vram,omitempty"`
		Model string   `json:"model,omitempty"`
		Count int      `json:"count,omitempty"`
	}
	return json.Marshal(nested{VRAM: g.VRAM, Model: g.Model, Count: g.Count})
}

// UnmarshalJSON accepts both the scalar shorthand and the nested object form.
func (g *GPURequest) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte(`null`)) {
		*g = GPURequest{}
		return nil
	}
	var scalar Quantity
	if err := json.Unmarshal(data, &scalar); err == nil {
		g.VRAM, g.Model, g.Count = scalar, "", 0
		return nil
	}
	var nested struct {
		VRAM  Quantity `json:"vram"`
		Model string   `json:"model"`
		Count int      `json:"count"`
	}
	if err := json.Unmarshal(data, &nested); err != nil {
		return fmt.Errorf("solti: decode resources.gpu: %w", err)
	}
	g.VRAM, g.Model, g.Count = nested.VRAM, nested.Model, nested.Count
	return nil
}

// VolumeMount is one entry of the job `volumes` map (keyed by volume name).
type VolumeMount struct {
	// Bucket is the target cloud storage bucket name (required).
	Bucket string `json:"bucket"`
	// MountPath is the absolute in-container mount destination (required).
	MountPath string `json:"mountPath"`
	// Connection optionally names the connection supplying credentials;
	// defaults to the first connection with bucket access.
	Connection string `json:"connection,omitempty"`
	// Prefix restricts the mount to a key/folder prefix in the bucket.
	Prefix string `json:"prefix,omitempty"`
}

// JobResources describes compute requests. When Resources is omitted the API
// applies defaults (cpu: 1, memory: "4Gi").
type JobResources struct {
	// CPU in cores (fractional values accepted by the API, e.g. 0.5).
	CPU float64 `json:"cpu,omitempty"`
	// Memory quantity (e.g. "32Gi").
	Memory Quantity `json:"memory,omitempty"`
	// GPU request — the shorthand {"24Gi"} equals {"vram": "24Gi"}.
	GPU *GPURequest `json:"gpu,omitempty"`
	// Storage is the boot/root disk size override: integer GiB ("100") or a
	// quantity ("100Gi", "102400Mi"); bounds 10–16384 GiB. Immutable after
	// submission. Omitted: provider default (AWS 20 GiB, GCP 20 GB, Azure 30 GiB).
	Storage Quantity `json:"storage,omitempty"`
}

// JobDefinition is a job template without name/namePrefix/runAfter — used for
// cronjob definitions and workflow node templates. Wire keys match the job
// create payload (maxRetries, mountPath).
type JobDefinition struct {
	Image      string                 `json:"image,omitempty"`
	Command    []string               `json:"command,omitempty"`
	Args       []string               `json:"args,omitempty"`
	Env        map[string]string      `json:"env,omitempty"`
	Volumes    map[string]VolumeMount `json:"volumes,omitempty"`
	Resources  *JobResources          `json:"resources,omitempty"`
	Cloud      []string               `json:"cloud,omitempty"`
	Region     []string               `json:"region,omitempty"`
	MaxRetries int                    `json:"maxRetries,omitempty"`
	Labels     map[string]string      `json:"labels,omitempty"`
	Tags       []string               `json:"tags,omitempty"`
}

// WorkflowTemplate is one DAG node template: a job definition plus its node
// name, optional dependency edges, and optional static fan-out
// (WithItems/WithSequence — mutually exclusive per template).
type WorkflowTemplate struct {
	// Name of the template (unique within the workflow; slug format).
	Name string `json:"name"`
	// Job is the standard job definition executed by this node.
	Job JobDefinition `json:"job"`
	// Dependencies lists upstream template names (absent = root node).
	Dependencies []string `json:"dependencies,omitempty"`
	// WithItems fans out one node job per item; "{{item}}" is substituted
	// into string values of command/args/env/labels.
	WithItems []any `json:"withItems,omitempty"`
	// WithSequence fans out over an integer range; mutually exclusive with
	// WithItems.
	WithSequence *WithSequence `json:"withSequence,omitempty"`
}

// WithSequence is the range form of static fan-out.
type WithSequence struct {
	Start int `json:"start"`
	End   int `json:"end"`
	Step  int `json:"step,omitempty"`
}

// Connection credential structs. Credentials are merged FLAT into the create
// payload (top-level fields, CLI wire format) — never nested.
type AWSCredentials struct {
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	Region          string `json:"region,omitempty"`
}

// GCPCredentials authenticate a GCP connection.
type GCPCredentials struct {
	GCPProjectID string `json:"gcp_project_id"`
	// KeyfileJSON is the stringified service-account key JSON; empty for
	// ADC-style credentials.
	KeyfileJSON string `json:"keyfile_json,omitempty"`
}

// AzureCredentials authenticate an Azure connection.
type AzureCredentials struct {
	ClientID       string `json:"client_id"`
	ClientSecret   string `json:"client_secret"`
	SubscriptionID string `json:"subscription_id"`
	TenantID       string `json:"tenant_id"`
}

// R2Credentials authenticate a Cloudflare R2 connection.
type R2Credentials struct {
	AccountID       string `json:"account_id"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

// GithubCredentials authenticate a GitHub connection (PAT flow).
type GithubCredentials struct {
	AccessToken string `json:"access_token"`
}

// Resource is one discovered cloud resource (storage bucket, container image
// repository, or VM pool). Metadata carries provider-specific extras.
type Resource struct {
	Type           string         `json:"type"` // storage | repository | vm-pool
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	ConnectionID   string         `json:"connection_id"`
	ConnectionType string         `json:"connection_type"`
	Platform       string         `json:"platform"`
	ProviderScope  string         `json:"provider_scope"`
	Metadata       map[string]any `json:"metadata"`
}
