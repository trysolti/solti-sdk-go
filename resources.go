package solti

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// ResourcesResource is the /1/resources namespace — cloud resource discovery
// across the project's connections (viewer role or higher). Partial-failure
// semantics: a failing connection is skipped without failing the request.
type ResourcesResource struct {
	client *Client
}

func (r *ResourcesResource) list(ctx context.Context, path string, connectionID string) ([]Resource, error) {
	query := url.Values{}
	if connectionID != "" {
		query.Set("connection_id", connectionID)
	}
	body, err := r.client.do(ctx, http.MethodGet, "resources/"+path, query, nil)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, nil
	}
	var envelope struct {
		Items []Resource `json:"-"`
	}
	// The envelope key differs per endpoint; decode generically.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("solti: decode resources response: %w", err)
	}
	for _, key := range []string{"storages", "repositories", "virtual_machine_pools"} {
		if item, ok := raw[key]; ok {
			if err := json.Unmarshal(item, &envelope.Items); err != nil {
				return nil, fmt.Errorf("solti: decode resources response: %w", err)
			}
			return envelope.Items, nil
		}
	}
	return nil, nil
}

// ListStorages discovers storage buckets/containers (AWS S3, GCP GCS, Azure
// Blob, Cloudflare R2). Pass connectionID to filter to one connection.
func (r *ResourcesResource) ListStorages(ctx context.Context, connectionID string) ([]Resource, error) {
	return r.list(ctx, "storages", connectionID)
}

// ListRepositories discovers container image repositories (AWS ECR, GCP
// Artifact Registry, Azure CR, GHCR, Docker Registry).
func (r *ResourcesResource) ListRepositories(ctx context.Context, connectionID string) ([]Resource, error) {
	return r.list(ctx, "repositories", connectionID)
}

// ListVMPools discovers virtual machine compute scopes (one per connection
// scope, plus Solti-managed platform pools).
func (r *ResourcesResource) ListVMPools(ctx context.Context, connectionID string) ([]Resource, error) {
	return r.list(ctx, "virtual-machine-pools", connectionID)
}
