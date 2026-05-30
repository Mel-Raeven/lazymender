package mender

import (
	"context"
	"net/http"
	"net/url"
)

const deviceConfigBase = "/api/management/v1/deviceconfig/configurations/device/"

// GetDeviceConfiguration returns both the desired and reported configuration.
func (c *Client) GetDeviceConfiguration(ctx context.Context, deviceID string) (*DeviceConfiguration, error) {
	var out DeviceConfiguration
	if err := c.get(ctx, deviceConfigBase+url.PathEscape(deviceID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetDeviceConfiguration stores the desired configuration for a device.
// This does not push it to the device; call DeployDeviceConfiguration after.
func (c *Client) SetDeviceConfiguration(ctx context.Context, deviceID string, cfg map[string]string) error {
	return c.doJSON(ctx, http.MethodPut, deviceConfigBase+url.PathEscape(deviceID), cfg, nil)
}

// DeployDeviceConfiguration triggers a configuration deployment to the device
// and returns the resulting deployment ID.
func (c *Client) DeployDeviceConfiguration(ctx context.Context, deviceID string, retries int) (string, error) {
	body := map[string]int{"retries": retries}
	var out struct {
		DeploymentID string `json:"deployment_id"`
	}
	err := c.doJSON(ctx, http.MethodPost, deviceConfigBase+url.PathEscape(deviceID)+"/deploy", body, &out)
	return out.DeploymentID, err
}
