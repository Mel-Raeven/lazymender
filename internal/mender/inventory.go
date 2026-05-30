package mender

import (
	"context"
	"net/url"
)

// ListInventoryDevices returns devices with their inventory attributes.
// status may be empty or one of: accepted, pending, rejected, preauthorized.
func (c *Client) ListInventoryDevices(ctx context.Context, status string, page, perPage int) ([]InventoryDevice, error) {
	q := pageParams(page, perPage)
	if status != "" {
		q.Set("status", status)
	}
	var out []InventoryDevice
	err := c.get(ctx, "/api/management/v1/inventory/devices", q, &out)
	return out, err
}

// GetInventoryDevice returns a single device's inventory attributes.
func (c *Client) GetInventoryDevice(ctx context.Context, id string) (*InventoryDevice, error) {
	var out InventoryDevice
	if err := c.get(ctx, "/api/management/v1/inventory/devices/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
