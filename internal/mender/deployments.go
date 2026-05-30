package mender

import (
	"context"
	"net/http"
	"net/url"
)

const deploymentsBase = "/api/management/v1/deployments/deployments"

// ListDeployments returns deployments, newest first, with pagination.
func (c *Client) ListDeployments(ctx context.Context, page, perPage int) ([]Deployment, error) {
	q := pageParams(page, perPage)
	var out []Deployment
	err := c.get(ctx, deploymentsBase, q, &out)
	return out, err
}

// GetDeployment returns a single deployment's summary and stats.
func (c *Client) GetDeployment(ctx context.Context, id string) (*Deployment, error) {
	var out Deployment
	if err := c.get(ctx, deploymentsBase+"/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDeploymentStatistics returns per-status device counts for a deployment.
// Current Mender API versions expose statistics on this dedicated endpoint
// rather than inlining them in the deployment object, so the deployment's own
// Stats field comes back zeroed.
func (c *Client) GetDeploymentStatistics(ctx context.Context, id string) (DeploymentStats, error) {
	var out DeploymentStats
	err := c.get(ctx, deploymentsBase+"/"+url.PathEscape(id)+"/statistics", nil, &out)
	return out, err
}

// ListDeploymentDevices returns the per-device status within a deployment.
func (c *Client) ListDeploymentDevices(ctx context.Context, id string) ([]DeploymentDevice, error) {
	var out []DeploymentDevice
	err := c.get(ctx, deploymentsBase+"/"+url.PathEscape(id)+"/devices", nil, &out)
	return out, err
}

// CreateDeploymentRequest is the body for creating a static deployment.
type CreateDeploymentRequest struct {
	Name         string   `json:"name"`
	ArtifactName string   `json:"artifact_name"`
	Devices      []string `json:"devices"`
}

// CreateDeployment creates a deployment of artifactName to the given device IDs
// and returns the new deployment ID. Uses the v1 (static device list) endpoint,
// which is available on all Mender plans.
func (c *Client) CreateDeployment(ctx context.Context, req CreateDeploymentRequest) (string, error) {
	resp, err := c.doRaw(ctx, http.MethodPost, deploymentsBase, req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", decodeResponse(resp, http.MethodPost, deploymentsBase, nil)
	}
	// The deployment ID is returned in the Location header.
	loc := resp.Header.Get("Location")
	if i := lastSlash(loc); i >= 0 {
		return loc[i+1:], nil
	}
	return loc, nil
}

// AbortDeployment aborts an in-progress deployment.
func (c *Client) AbortDeployment(ctx context.Context, id string) error {
	body := map[string]string{"status": "aborted"}
	return c.doJSON(ctx, http.MethodPut, deploymentsBase+"/"+url.PathEscape(id)+"/status", body, nil)
}

func lastSlash(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '/' {
			return i
		}
	}
	return -1
}
