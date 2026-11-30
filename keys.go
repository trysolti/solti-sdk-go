package solti

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// KeyCreateInput is the POST /1/keys payload (admin role required).
type KeyCreateInput struct {
	// Name is the unique key name (required).
	Name string `json:"name"`
	// Role is the key role: "admin", "developer", or "viewer".
	Role string `json:"role"`
	// ExpiresAt is an optional ISO 8601 expiry.
	ExpiresAt string `json:"expires_at,omitempty"`
}

// KeyCreateResponse is the POST /1/keys response — the clear-text token is
// shown exactly once. Token is normalized from whichever wire key the API
// returned (value | api_key | token).
type KeyCreateResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
	// Token is the clear-text key; store it immediately — it cannot be
	// retrieved again.
	Token string
}

// UnmarshalJSON normalizes the token across wire keys.
func (k *KeyCreateResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Value     string `json:"value"`
		APIKey    string `json:"api_key"`
		Token     string `json:"token"`
		Role      string `json:"role"`
		CreatedAt string `json:"created_at"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("solti: decode key create response: %w", err)
	}
	k.ID = raw.ID
	k.Name = raw.Name
	k.Role = raw.Role
	k.CreatedAt = raw.CreatedAt
	k.ExpiresAt = raw.ExpiresAt
	switch {
	case raw.Value != "":
		k.Token = raw.Value
	case raw.APIKey != "":
		k.Token = raw.APIKey
	default:
		k.Token = raw.Token
	}
	return nil
}

// Key is an API key as returned by GET /1/keys (the token itself is never
// returned after creation).
type Key struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Prefix     string `json:"prefix"`
	LastUsedAt string `json:"last_used_at"`
	CreatedAt  string `json:"created_at"`
	ExpiresAt  string `json:"expires_at"`
}

// KeyListOptions filters GET /1/keys.
type KeyListOptions struct {
	// Limit caps the page size (default 50, max 200).
	Limit int
	// Offset skips items.
	Offset int
}

func (o *KeyListOptions) values() url.Values {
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

// KeyList is the GET /1/keys envelope.
type KeyList struct {
	Keys   []*Key `json:"keys"`
	Total  int    `json:"total"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// KeysResource is the /1/keys namespace (admin role).
type KeysResource struct {
	client *Client
}

// Create mints a new key and returns its clear-text token exactly once.
func (r *KeysResource) Create(ctx context.Context, input *KeyCreateInput) (*KeyCreateResponse, error) {
	if input == nil || input.Name == "" || input.Role == "" {
		return nil, fmt.Errorf("solti: keys.Create requires Name and Role")
	}
	body, err := r.client.do(ctx, http.MethodPost, "keys", nil, input)
	if err != nil {
		return nil, err
	}
	created := &KeyCreateResponse{}
	if err := decodeJSON(body, created); err != nil {
		return nil, err
	}
	return created, nil
}

// List fetches a page of keys (never includes the token).
func (r *KeysResource) List(ctx context.Context, opts *KeyListOptions) (*KeyList, error) {
	body, err := r.client.do(ctx, http.MethodGet, "keys", opts.values(), nil)
	if err != nil {
		return nil, err
	}
	list := &KeyList{}
	if err := decodeJSON(body, list); err != nil {
		return nil, err
	}
	return list, nil
}

// Delete revokes a key synchronously (UUID or name).
func (r *KeysResource) Delete(ctx context.Context, keyIDOrName string) error {
	_, err := r.client.do(ctx, http.MethodDelete, "keys/"+urlEscapePath(keyIDOrName), nil, nil)
	return err
}
