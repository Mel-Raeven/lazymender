package workflow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mender"
)

// fakeServer simulates the subset of the Mender API used by the workflow.
func fakeServer(t *testing.T, accepted bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/api/management/v2/devauth/devices/dev1", func(w http.ResponseWriter, r *http.Request) {
		status := "pending"
		if accepted {
			status = "accepted"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"dev1","status":"` + status + `","auth_sets":[{"id":"as1","status":"` + status + `"}]}`))
	})

	// Device configuration: set + deploy.
	mux.HandleFunc("/api/management/v1/deviceconfig/configurations/device/dev1", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/management/v1/deviceconfig/configurations/device/dev1/deploy", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"deployment_id":"cfgdep1"}`))
	})

	// Config deployment status -> finished/success.
	mux.HandleFunc("/api/management/v1/deployments/deployments/cfgdep1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"cfgdep1","status":"finished","stats":{"success":1}}`))
	})

	// Create artifact deployment.
	mux.HandleFunc("/api/management/v1/deployments/deployments", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/api/management/v1/deployments/deployments/dep1")
		w.WriteHeader(http.StatusCreated)
	})
	// Artifact deployment per-device status -> success.
	mux.HandleFunc("/api/management/v1/deployments/deployments/dep1/devices", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"dev1","status":"success"}]`))
	})

	return httptest.NewServer(mux)
}

func testRunner(srv *httptest.Server) *Runner {
	c := mender.New(srv.URL, "tok", mender.WithHTTPClient(srv.Client()))
	return &Runner{Client: c, PollInterval: 5 * time.Millisecond, StepTimeout: 2 * time.Second}
}

var testProfile = config.Profile{
	Name:         "p",
	ArtifactName: "docker-app-v1",
	Config:       map[string]string{"tz": "UTC"},
}

func TestSequentialSuccess(t *testing.T) {
	srv := fakeServer(t, true)
	defer srv.Close()
	r := testRunner(srv)

	var seen []Event
	err := r.Run(context.Background(), "dev1", testProfile, func(e Event) {
		seen = append(seen, e)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Each step should end in success.
	final := map[Step]State{}
	for _, e := range seen {
		final[e.Step] = e.State
	}
	for _, step := range Steps {
		if final[step] != StateSuccess {
			t.Errorf("step %q final state = %q, want success", step, final[step])
		}
	}
}

func TestSequentialStopsWhenNotAccepted(t *testing.T) {
	srv := fakeServer(t, false)
	defer srv.Close()
	r := testRunner(srv)

	var configRan bool
	err := r.Run(context.Background(), "dev1", testProfile, func(e Event) {
		if e.Step == StepConfiguration {
			configRan = true
		}
	})
	if err == nil {
		t.Fatal("expected error for unaccepted device")
	}
	if configRan {
		t.Error("configuration step ran despite failed precheck")
	}
}
