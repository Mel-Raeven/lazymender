package mender

import (
	"context"
	"net/http"
	"net/url"
)

// ListDevAuthDevices lists devices known to the device-authentication service.
// status may be empty or one of: pending, accepted, rejected, preauthorized, noauth.
func (c *Client) ListDevAuthDevices(ctx context.Context, status string, page, perPage int) ([]DevAuthDevice, error) {
	q := pageParams(page, perPage)
	if status != "" {
		q.Set("status", status)
	}
	var out []DevAuthDevice
	err := c.get(ctx, "/api/management/v2/devauth/devices", q, &out)
	return out, err
}

// GetDevAuthDevice returns a single device's auth information.
func (c *Client) GetDevAuthDevice(ctx context.Context, id string) (*DevAuthDevice, error) {
	var out DevAuthDevice
	if err := c.get(ctx, "/api/management/v2/devauth/devices/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetAuthSetStatus updates the status of a device's auth set.
// status is typically "accepted", "rejected" or "dismissed".
func (c *Client) SetAuthSetStatus(ctx context.Context, deviceID, authSetID, status string) error {
	path := "/api/management/v2/devauth/devices/" + url.PathEscape(deviceID) +
		"/auth/" + url.PathEscape(authSetID) + "/status"
	return c.doJSON(ctx, http.MethodPut, path, map[string]string{"status": status}, nil)
}

// AcceptDevice accepts the device's first pending auth set. It returns an error
// if the device has no pending auth set.
func (c *Client) AcceptDevice(ctx context.Context, deviceID string) error {
	return c.actOnPendingAuthSet(ctx, deviceID, "accepted")
}

// RejectDevice rejects the device's first pending auth set.
func (c *Client) RejectDevice(ctx context.Context, deviceID string) error {
	return c.actOnPendingAuthSet(ctx, deviceID, "rejected")
}

func (c *Client) actOnPendingAuthSet(ctx context.Context, deviceID, status string) error {
	dev, err := c.GetDevAuthDevice(ctx, deviceID)
	if err != nil {
		return err
	}
	authSetID := ""
	for _, as := range dev.AuthSets {
		if as.Status == "pending" {
			authSetID = as.ID
			break
		}
	}
	if authSetID == "" && len(dev.AuthSets) > 0 {
		authSetID = dev.AuthSets[0].ID
	}
	if authSetID == "" {
		return &APIError{Status: http.StatusNotFound, Method: http.MethodPut,
			Path: "devauth", Message: "device has no auth sets"}
	}
	return c.SetAuthSetStatus(ctx, deviceID, authSetID, status)
}

// IsAccepted reports whether the device's overall auth status is accepted.
func (c *Client) IsAccepted(ctx context.Context, deviceID string) (bool, error) {
	dev, err := c.GetDevAuthDevice(ctx, deviceID)
	if err != nil {
		return false, err
	}
	return dev.Status == "accepted", nil
}
