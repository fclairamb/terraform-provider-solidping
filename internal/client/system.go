package client

import (
	"context"
	"net/http"
)

// SystemParameter is a server-wide parameter of a self-hosted instance
// (super admin). Secret values are masked with "******" in every read.
type SystemParameter struct {
	Key       string `json:"key"`
	Value     any    `json:"value"`
	Secret    bool   `json:"secret"`
	UpdatedAt string `json:"updatedAt"`
}

// ListSystemParameters lists the server-wide parameters (secret values are
// masked).
func (c *Client) ListSystemParameters(ctx context.Context) ([]SystemParameter, error) {
	var out listEnvelope[SystemParameter]

	return out.Data, c.do(ctx, http.MethodGet, "/api/v1/system/parameters", nil, &out)
}

// GetSystemParameter reads one server-wide parameter. The value is masked
// with "******" when it is secret.
func (c *Client) GetSystemParameter(ctx context.Context, key string) (*SystemParameter, error) {
	var out SystemParameter

	return &out, c.do(ctx, http.MethodGet, "/api/v1/system/parameters/"+key, nil, &out)
}

// SetSystemParameter creates or rotates a server-wide parameter (PUT is an
// upsert). The value may be any JSON value; known keys are validated by the
// server.
func (c *Client) SetSystemParameter(ctx context.Context, key string, body Payload) (*SystemParameter, error) {
	var out SystemParameter

	return &out, c.do(ctx, http.MethodPut, "/api/v1/system/parameters/"+key, body, &out)
}

// DeleteSystemParameter deletes a server-wide parameter (a soft delete).
func (c *Client) DeleteSystemParameter(ctx context.Context, key string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/system/parameters/"+key, nil, nil)
}

// SystemRegion is a cloud region of a self-hosted instance. The server falls
// back to the slug when the name is unset and returns an empty emoji when
// none is set.
type SystemRegion struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

// SystemRegionConfig is the cloud region list of a self-hosted instance and
// the regions a check created without regions runs from.
type SystemRegionConfig struct {
	Regions        []SystemRegion `json:"regions"`
	DefaultRegions []string       `json:"defaultRegions"`
	ManagedByEnv   bool           `json:"managedByEnv"`
}

// GetSystemRegions reads the cloud region configuration of the instance.
func (c *Client) GetSystemRegions(ctx context.Context) (*SystemRegionConfig, error) {
	var out SystemRegionConfig

	return &out, c.do(ctx, http.MethodGet, "/api/v1/system/regions", nil, &out)
}

// SetSystemRegions replaces the cloud region configuration. Regions still
// used by checks, jobs or workers cannot be removed, and when SP_REGIONS is
// set the server rewrites the list at every boot.
func (c *Client) SetSystemRegions(ctx context.Context, body Payload) (*SystemRegionConfig, error) {
	var out SystemRegionConfig

	return &out, c.do(ctx, http.MethodPut, "/api/v1/system/regions", body, &out)
}
