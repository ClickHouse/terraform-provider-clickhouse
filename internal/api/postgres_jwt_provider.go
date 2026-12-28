package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

const postgresJWTProvidersPath = "/jwtProviders"

type PostgresJWTProvider struct {
	ID       string `json:"id"`
	Issuer   string `json:"issuer"`
	Audience string `json:"audience"`
	JWKSURL  string `json:"jwksUrl"`
	// Nil when the token subject must be the role name.
	Subjects  map[string]string `json:"subjects,omitempty"`
	CreatedAt string            `json:"createdAt"`
}

type PostgresJWTProviderCreate struct {
	Issuer   string            `json:"issuer"`
	Audience string            `json:"audience"`
	JWKSURL  string            `json:"jwksUrl"`
	Subjects map[string]string `json:"subjects,omitempty"`
}

// PostgresJWTProviderUpdate changes only the fields that are set. Sending
// jwksUrl makes the server fetch the key set. Subjects pointing to a nil map
// is sent as null, which removes the subject map.
type PostgresJWTProviderUpdate struct {
	Audience *string            `json:"audience,omitempty"`
	JWKSURL  *string            `json:"jwksUrl,omitempty"`
	Subjects *map[string]string `json:"subjects,omitempty"`
}

func (c *ClientImpl) postgresJWTProviderPath(postgresID, providerID string) string {
	path := postgresJWTProvidersPath
	if providerID != "" {
		path += "/" + url.PathEscape(providerID)
	}
	return c.getPostgresPath(postgresID, path)
}

func (c *ClientImpl) ListPostgresJWTProviders(ctx context.Context, postgresID string) ([]PostgresJWTProvider, error) {
	return listAll[PostgresJWTProvider](ctx, c, c.postgresJWTProviderPath(postgresID, ""), nil)
}

func (c *ClientImpl) GetPostgresJWTProvider(ctx context.Context, postgresID, providerID string) (*PostgresJWTProvider, error) {
	req, err := http.NewRequest(http.MethodGet, c.postgresJWTProviderPath(postgresID, providerID), nil)
	if err != nil {
		return nil, err
	}
	return c.doPostgresJWTProviderRequest(ctx, req)
}

func (c *ClientImpl) CreatePostgresJWTProvider(ctx context.Context, postgresID string, body PostgresJWTProviderCreate) (*PostgresJWTProvider, error) {
	return c.sendPostgresJWTProvider(ctx, http.MethodPost, postgresID, "", body)
}

func (c *ClientImpl) UpdatePostgresJWTProvider(ctx context.Context, postgresID, providerID string, body PostgresJWTProviderUpdate) (*PostgresJWTProvider, error) {
	return c.sendPostgresJWTProvider(ctx, http.MethodPatch, postgresID, providerID, body)
}

// DeletePostgresJWTProvider counts a missing provider as deleted.
func (c *ClientImpl) DeletePostgresJWTProvider(ctx context.Context, postgresID, providerID string) error {
	req, err := http.NewRequest(http.MethodDelete, c.postgresJWTProviderPath(postgresID, providerID), nil)
	if err != nil {
		return err
	}
	if _, err := c.doRequest(ctx, req); err != nil && !IsNotFound(err) {
		return err
	}
	return nil
}

func (c *ClientImpl) sendPostgresJWTProvider(ctx context.Context, method, postgresID, providerID string, body any) (*PostgresJWTProvider, error) {
	rb, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, c.postgresJWTProviderPath(postgresID, providerID), bytes.NewReader(rb))
	if err != nil {
		return nil, err
	}
	return c.doPostgresJWTProviderRequest(ctx, req)
}

func (c *ClientImpl) doPostgresJWTProviderRequest(ctx context.Context, req *http.Request) (*PostgresJWTProvider, error) {
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	resp := ResponseWithResult[PostgresJWTProvider]{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal Postgres JWT provider: %w", err)
	}
	if resp.Result.ID == "" {
		return nil, errors.New("the API returned a Postgres JWT provider without an ID")
	}
	return &resp.Result, nil
}
