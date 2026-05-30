package mock

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mender"
	"github.com/scarydemon/lazymender/internal/workflow"
)

// newTestServer returns a mock whose progression we drive manually via advance.
func newTestServer(t *testing.T) (*store, *mender.Client) {
	t.Helper()
	st := newStore()
	ts := httptest.NewServer(st.handler())
	t.Cleanup(ts.Close)
	c := mender.New(ts.URL, "mock-token", mender.WithHTTPClient(ts.Client()))
	return st, c
}

func TestMockInventoryAndAccept(t *testing.T) {
	st, c := newTestServer(t)
	ctx := context.Background()

	all, err := c.ListInventoryDevices(ctx, "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(st.deviceOrder) {
		t.Fatalf("got %d devices, want %d", len(all), len(st.deviceOrder))
	}

	pending, err := c.ListInventoryDevices(ctx, "pending", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) == 0 {
		t.Fatal("expected at least one pending device")
	}

	id := pending[0].ID
	if err := c.AcceptDevice(ctx, id); err != nil {
		t.Fatalf("accept: %v", err)
	}
	ok, err := c.IsAccepted(ctx, id)
	if err != nil || !ok {
		t.Fatalf("device not accepted after accept (ok=%v err=%v)", ok, err)
	}
}

func TestMockArtifactUpload(t *testing.T) {
	st, c := newTestServer(t)
	ctx := context.Background()

	before := len(st.artifacts)

	path := filepath.Join(t.TempDir(), "my-app-v9.mender")
	if err := os.WriteFile(path, []byte("fake artifact bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadArtifact(ctx, path, "desc", nil); err != nil {
		t.Fatalf("upload: %v", err)
	}

	arts, err := c.ListArtifacts(ctx, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != before+1 {
		t.Fatalf("got %d artifacts, want %d", len(arts), before+1)
	}
	if arts[len(arts)-1].Name != "my-app-v9" {
		t.Errorf("uploaded artifact name = %q, want my-app-v9", arts[len(arts)-1].Name)
	}
}

func TestMockDeploymentProgresses(t *testing.T) {
	st, c := newTestServer(t)
	ctx := context.Background()

	accepted, _ := c.ListInventoryDevices(ctx, "accepted", 1, 100)
	if len(accepted) == 0 {
		t.Fatal("need an accepted device")
	}
	id := accepted[0].ID

	depID, err := c.CreateDeployment(ctx, mender.CreateDeploymentRequest{
		Name: "test", ArtifactName: "docker-app-v1.4", Devices: []string{id},
	})
	if err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	dep, _ := c.GetDeployment(ctx, depID)
	if dep.Status == "finished" {
		t.Fatal("deployment finished before any progression")
	}

	// Drive the lifecycle to completion deterministically.
	for i := 0; i < len(deployStages)+1; i++ {
		st.advance()
	}

	dep, err = c.GetDeployment(ctx, depID)
	if err != nil {
		t.Fatal(err)
	}
	if dep.Status != "finished" || dep.Stats.Success != 1 {
		t.Fatalf("deployment not successful: status=%s stats=%+v", dep.Status, dep.Stats)
	}
}

// TestMockDrivesFullSequentialWorkflow runs the actual workflow engine against
// the mock, advancing the mock in the background, proving the whole feature.
func TestMockDrivesFullSequentialWorkflow(t *testing.T) {
	st, c := newTestServer(t)
	ctx := context.Background()

	accepted, _ := c.ListInventoryDevices(ctx, "accepted", 1, 100)
	id := accepted[0].ID

	// Advance the mock rapidly in the background for the duration of the run.
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				st.advance()
				time.Sleep(time.Millisecond)
			}
		}
	}()

	r := &workflow.Runner{Client: c, PollInterval: time.Millisecond, StepTimeout: 5 * time.Second}
	profile := config.Profile{
		Name: "p", ArtifactName: "docker-app-v1.4",
		Config: map[string]string{"timezone": "UTC"},
	}

	final := map[workflow.Step]workflow.State{}
	err := r.Run(ctx, id, profile, func(e workflow.Event) { final[e.Step] = e.State })
	if err != nil {
		t.Fatalf("workflow failed: %v", err)
	}
	for _, step := range workflow.Steps {
		if final[step] != workflow.StateSuccess {
			t.Errorf("step %q = %q, want success", step, final[step])
		}
	}
}
