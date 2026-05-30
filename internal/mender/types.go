package mender

import "time"

// --- Device authentication ---

// AuthSet is a single identity/key pair for a device, with its auth status.
type AuthSet struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // pending | accepted | rejected | preauthorized | noauth
	DeviceID string `json:"device_id"`
}

// DevAuthDevice is a device as seen by the device-authentication service.
type DevAuthDevice struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	AuthSets  []AuthSet `json:"auth_sets"`
	CreatedTS time.Time `json:"created_ts"`
	UpdatedTS time.Time `json:"updated_ts"`
}

// --- Inventory ---

// InventoryAttr is a single reported inventory attribute.
type InventoryAttr struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
	Scope string `json:"scope"`
}

// InventoryDevice is a device with its inventory attributes.
type InventoryDevice struct {
	ID         string          `json:"id"`
	Attributes []InventoryAttr `json:"attributes"`
	UpdatedTS  time.Time       `json:"updated_ts"`
}

// Attr returns the value of a named attribute as a string, plus whether found.
func (d InventoryDevice) Attr(name string) (string, bool) {
	for _, a := range d.Attributes {
		if a.Name == name {
			return stringify(a.Value), true
		}
	}
	return "", false
}

// Name returns a human-friendly device name, falling back to the device ID.
func (d InventoryDevice) Name() string {
	for _, key := range []string{"name", "hostname"} {
		if v, ok := d.Attr(key); ok && v != "" {
			return v
		}
	}
	return d.ID
}

// DeviceType returns the reported device_type, used to match artifacts.
func (d InventoryDevice) DeviceType() string {
	v, _ := d.Attr("device_type")
	return v
}

// Status returns the auth status reported via inventory.
func (d InventoryDevice) Status() string {
	v, _ := d.Attr("status")
	return v
}

// --- Device configuration ---

// DeviceConfiguration holds both the desired (configured) and reported config.
type DeviceConfiguration struct {
	ConfiguredAt string            `json:"configured_at"`
	ReportedAt   string            `json:"reported_at"`
	Configured   map[string]string `json:"configured"`
	Reported     map[string]string `json:"reported"`
	DeploymentID string            `json:"deployment_id"`
}

// --- Artifacts & releases ---

// Artifact is an uploaded .mender artifact.
type Artifact struct {
	ID                    string    `json:"id"`
	Name                  string    `json:"name"`
	Description           string    `json:"description"`
	DeviceTypesCompatible []string  `json:"device_types_compatible"`
	Size                  int64     `json:"size"`
	Signed                bool      `json:"signed"`
	Modified              time.Time `json:"modified"`
}

// Release groups artifacts that share a name.
type Release struct {
	Name      string     `json:"name"`
	Artifacts []Artifact `json:"artifacts"`
	Modified  time.Time  `json:"modified"`
}

// --- Deployments ---

// DeploymentStats summarizes per-device outcomes of a deployment.
type DeploymentStats struct {
	Success     int `json:"success"`
	Failure     int `json:"failure"`
	Downloading int `json:"downloading"`
	Installing  int `json:"installing"`
	Rebooting   int `json:"rebooting"`
	Pending     int `json:"pending"`
	NoArtifact  int `json:"noartifact"`
	AlreadyInst int `json:"already-installed"`
	Aborted     int `json:"aborted"`
}

// Deployment is a software deployment to one or more devices.
type Deployment struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	ArtifactName string          `json:"artifact_name"`
	Status       string          `json:"status"` // pending | inprogress | finished
	Created      time.Time       `json:"created"`
	Finished     *time.Time      `json:"finished,omitempty"`
	DeviceCount  int             `json:"device_count"`
	Stats        DeploymentStats `json:"stats"`
}

// DeploymentDevice is the per-device status within a deployment.
type DeploymentDevice struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Log      bool   `json:"log"`
	DeviceID string `json:"device_id"`
}

func stringify(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	default:
		return sprint(t)
	}
}
