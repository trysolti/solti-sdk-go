package solti

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// ConnectionCreateInput is the POST /1/connections payload. Credential
// fields are merged flat at the top level (CLI wire format — never nested
// under "credentials"). Set Credentials to one of the typed credential
// structs (*AWSCredentials, *GCPCredentials, *AzureCredentials,
// *R2Credentials, *GithubCredentials) or to a map[string]any.
type ConnectionCreateInput struct {
	// Name is the unique connection name (required).
	Name string `json:"name"`
	// Type is the provider: "aws", "gcp", "azure", "r2", or "github".
	Type string `json:"type"`
	// Credentials carries the provider-specific fields (flattened onto the
	// payload). May be nil for flows where credentials arrive out-of-band.
	Credentials any `json:"-"`
}

// MarshalJSON flattens the typed credential struct into the payload body.
func (c ConnectionCreateInput) MarshalJSON() ([]byte, error) {
	body := map[string]any{
		"name": c.Name,
		"type": c.Type,
	}
	switch creds := c.Credentials.(type) {
	case nil:
	case *AWSCredentials, AWSCredentials, *GCPCredentials, GCPCredentials,
		*AzureCredentials, AzureCredentials, *R2Credentials, R2Credentials,
		*GithubCredentials, GithubCredentials:
		encoded, err := json.Marshal(creds)
		if err != nil {
			return nil, fmt.Errorf("solti: encode connection credentials: %w", err)
		}
		var flat map[string]any
		if err := json.Unmarshal(encoded, &flat); err != nil {
			return nil, fmt.Errorf("solti: encode connection credentials: %w", err)
		}
		for key, value := range flat {
			body[key] = value
		}
	case map[string]any:
		for key, value := range creds {
			body[key] = value
		}
	case map[string]string:
		for key, value := range creds {
			body[key] = value
		}
	default:
		return nil, fmt.Errorf("solti: connections.Create Credentials must be a typed credential struct or a map, got %T", c.Credentials)
	}
	return json.Marshal(body)
}

// Connection is a connection API response (credential values are redacted by
// the API; unknown fields are exposed via Fields).
type Connection struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	AuthMethod string `json:"auth_method"`
	CreatedAt  string `json:"created_at"`
	// Fields carries every other wire key (e.g. redacted credential fields,
	// provider metadata) verbatim.
	Fields map[string]any `json:"-"`
}

// UnmarshalJSON captures known keys into typed fields and the rest into
// Fields.
func (c *Connection) UnmarshalJSON(data []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("solti: decode connection: %w", err)
	}
	c.Fields = map[string]any{}
	for key, value := range raw {
		switch key {
		case "name":
			c.Name, _ = value.(string)
		case "type":
			c.Type, _ = value.(string)
		case "auth_method":
			c.AuthMethod, _ = value.(string)
		case "created_at":
			c.CreatedAt, _ = value.(string)
		default:
			c.Fields[key] = value
		}
	}
	return nil
}

// ConnectionListOptions filters GET /1/connections.
type ConnectionListOptions struct {
	// Limit caps the page size (default 50, max 200).
	Limit int
	// Offset skips items.
	Offset int
}

func (o *ConnectionListOptions) values() url.Values {
	query := url.Values{}
	if o == nil {
		return query
	}
	if o.Limit > 0 {
		query.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		query.Set("offset", strconv.Itoa(o.Offset))
	}
	return query
}

// ConnectionList is the GET /1/connections envelope.
type ConnectionList struct {
	Connections []*Connection `json:"connections"`
	Total       int           `json:"total"`
	Offset      int           `json:"offset"`
	Limit       int           `json:"limit"`
}

// ConnectionsResource is the /1/connections namespace.
type ConnectionsResource struct {
	client *Client
}

// Create stores a cloud credential integration.
func (r *ConnectionsResource) Create(ctx context.Context, input *ConnectionCreateInput) (*Connection, error) {
	if input == nil || input.Name == "" || input.Type == "" {
		return nil, fmt.Errorf("solti: connections.Create requires Name and Type")
	}
	body, err := r.client.do(ctx, http.MethodPost, "connections", nil, input)
	if err != nil {
		return nil, err
	}
	connection := &Connection{}
	if err := decodeJSON(body, connection); err != nil {
		return nil, err
	}
	return connection, nil
}

// Get fetches a connection by name.
func (r *ConnectionsResource) Get(ctx context.Context, name string) (*Connection, error) {
	body, err := r.client.do(ctx, http.MethodGet, "connections/"+urlEscapePath(name), nil, nil)
	if err != nil {
		return nil, err
	}
	connection := &Connection{}
	if err := decodeJSON(body, connection); err != nil {
		return nil, err
	}
	return connection, nil
}

// List fetches a page of connections.
func (r *ConnectionsResource) List(ctx context.Context, opts *ConnectionListOptions) (*ConnectionList, error) {
	body, err := r.client.do(ctx, http.MethodGet, "connections", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &ConnectionList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	return list, nil
}

// Delete removes a stored connection.
func (r *ConnectionsResource) Delete(ctx context.Context, name string) error {
	_, err := r.client.do(ctx, http.MethodDelete, "connections/"+urlEscapePath(name), nil, nil)
	return err
}
