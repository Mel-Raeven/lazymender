package mender

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(h http.Handler) (*Client, *httptest.Server) {
	srv := httptest.NewServer(h)
	c := New(srv.URL, "test-token", WithHTTPClient(srv.Client()))
	return c, srv
}

func TestListInventoryDevices(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/management/v1/inventory/devices", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("missing bearer token, got %q", got)
		}
		if r.URL.Query().Get("status") != "accepted" {
			t.Errorf("expected status=accepted, got %q", r.URL.Query().Get("status"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"dev1","attributes":[
			{"name":"name","value":"robot-01","scope":"inventory"},
			{"name":"device_type","value":"raspberrypi4","scope":"inventory"},
			{"name":"status","value":"accepted","scope":"identity"}]}]`))
	})
	c, srv := newTestClient(mux)
	defer srv.Close()

	devs, err := c.ListInventoryDevices(context.Background(), "accepted", 1, 50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(devs) != 1 {
		t.Fatalf("expected 1 device, got %d", len(devs))
	}
	if devs[0].Name() != "robot-01" {
		t.Errorf("Name() = %q, want robot-01", devs[0].Name())
	}
	if devs[0].DeviceType() != "raspberrypi4" {
		t.Errorf("DeviceType() = %q", devs[0].DeviceType())
	}
	if devs[0].Status() != "accepted" {
		t.Errorf("Status() = %q", devs[0].Status())
	}
}

func TestAPIErrorMessage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/management/v1/inventory/devices", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"the token is invalid"}`))
	})
	c, srv := newTestClient(mux)
	defer srv.Close()

	err := c.Ping(context.Background())
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", apiErr.Status)
	}
	if apiErr.Message != "the token is invalid" {
		t.Errorf("message = %q", apiErr.Message)
	}
}

func TestCreateDeploymentParsesLocation(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/management/v1/deployments/deployments", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		w.Header().Set("Location", "https://example.com/api/management/v1/deployments/deployments/abc123")
		w.WriteHeader(http.StatusCreated)
	})
	c, srv := newTestClient(mux)
	defer srv.Close()

	id, err := c.CreateDeployment(context.Background(), CreateDeploymentRequest{
		Name: "n", ArtifactName: "a", Devices: []string{"dev1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "abc123" {
		t.Errorf("id = %q, want abc123", id)
	}
}

func TestAcceptDevicePicksPendingAuthSet(t *testing.T) {
	var putPath string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/management/v2/devauth/devices/dev1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"dev1","status":"pending","auth_sets":[
			{"id":"as-rejected","status":"rejected","device_id":"dev1"},
			{"id":"as-pending","status":"pending","device_id":"dev1"}]}`))
	})
	mux.HandleFunc("/api/management/v2/devauth/devices/dev1/auth/as-pending/status",
		func(w http.ResponseWriter, r *http.Request) {
			putPath = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		})
	c, srv := newTestClient(mux)
	defer srv.Close()

	if err := c.AcceptDevice(context.Background(), "dev1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if putPath != "/api/management/v2/devauth/devices/dev1/auth/as-pending/status" {
		t.Errorf("accepted wrong auth set, path = %q", putPath)
	}
}
