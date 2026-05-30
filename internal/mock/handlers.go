package mock

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/scarydemon/lazymender/internal/mender"
)

func (s *store) handler() http.Handler {
	mux := http.NewServeMux()

	// Inventory
	mux.HandleFunc("GET /api/management/v1/inventory/devices", s.listInventory)
	mux.HandleFunc("GET /api/management/v1/inventory/devices/{id}", s.getInventory)

	// Device authentication
	mux.HandleFunc("GET /api/management/v2/devauth/devices", s.listDevAuth)
	mux.HandleFunc("GET /api/management/v2/devauth/devices/{id}", s.getDevAuth)
	mux.HandleFunc("PUT /api/management/v2/devauth/devices/{id}/auth/{aid}/status", s.setAuthStatus)

	// Device configuration
	mux.HandleFunc("GET /api/management/v1/deviceconfig/configurations/device/{id}", s.getConfig)
	mux.HandleFunc("PUT /api/management/v1/deviceconfig/configurations/device/{id}", s.setConfig)
	mux.HandleFunc("POST /api/management/v1/deviceconfig/configurations/device/{id}/deploy", s.deployConfig)

	// Artifacts & releases
	mux.HandleFunc("GET /api/management/v1/deployments/artifacts", s.listArtifacts)
	mux.HandleFunc("GET /api/management/v2/deployments/deployments/releases", s.listReleases)
	mux.HandleFunc("POST /api/management/v1/deployments/artifacts", s.uploadArtifact)
	mux.HandleFunc("DELETE /api/management/v1/deployments/artifacts/{id}", s.deleteArtifact)

	// Deployments
	mux.HandleFunc("GET /api/management/v1/deployments/deployments", s.listDeployments)
	mux.HandleFunc("POST /api/management/v1/deployments/deployments", s.createDeployment)
	mux.HandleFunc("GET /api/management/v1/deployments/deployments/{id}", s.getDeployment)
	mux.HandleFunc("GET /api/management/v1/deployments/deployments/{id}/statistics", s.getDeploymentStats)
	mux.HandleFunc("GET /api/management/v1/deployments/deployments/{id}/devices", s.getDeploymentDevices)
	mux.HandleFunc("PUT /api/management/v1/deployments/deployments/{id}/status", s.abortDeployment)

	return logging(mux)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// logging is a no-op placeholder kept simple; the mock stays quiet by default.
func logging(h http.Handler) http.Handler { return h }

func (d *mockDevice) inventoryDevice() mender.InventoryDevice {
	return mender.InventoryDevice{ID: d.id, Attributes: d.inventory, UpdatedTS: time.Now()}
}

func (d *mockDevice) devAuthDevice() mender.DevAuthDevice {
	return mender.DevAuthDevice{
		ID:     d.id,
		Status: d.status,
		AuthSets: []mender.AuthSet{
			{ID: d.authSetID, Status: d.status, DeviceID: d.id},
		},
	}
}

// --- inventory handlers ---

func (s *store) listInventory(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := r.URL.Query().Get("status")
	out := []mender.InventoryDevice{}
	for _, id := range s.deviceOrder {
		d := s.devices[id]
		if status != "" && d.status != status {
			continue
		}
		out = append(out, d.inventoryDevice())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *store) getInventory(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, d.inventoryDevice())
}

// --- devauth handlers ---

func (s *store) listDevAuth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := r.URL.Query().Get("status")
	out := []mender.DevAuthDevice{}
	for _, id := range s.deviceOrder {
		d := s.devices[id]
		if status != "" && d.status != status {
			continue
		}
		out = append(out, d.devAuthDevice())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *store) getDevAuth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, d.devAuthDevice())
}

func (s *store) setAuthStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "device not found")
		return
	}
	switch body.Status {
	case "accepted", "rejected":
		d.status = body.Status
		s.setInventoryStatus(d, body.Status)
	case "dismissed":
		d.status = "noauth"
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *store) setInventoryStatus(d *mockDevice, status string) {
	for i := range d.inventory {
		if d.inventory[i].Name == "status" {
			d.inventory[i].Value = status
			return
		}
	}
}

// --- device configuration handlers ---

func (s *store) getConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.configs[r.PathValue("id")]
	if cfg == nil {
		cfg = &mender.DeviceConfiguration{Configured: map[string]string{}, Reported: map[string]string{}}
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *store) setConfig(w http.ResponseWriter, r *http.Request) {
	var desired map[string]string
	if err := json.NewDecoder(r.Body).Decode(&desired); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	cfg := s.configs[id]
	if cfg == nil {
		cfg = &mender.DeviceConfiguration{Reported: map[string]string{}}
		s.configs[id] = cfg
	}
	cfg.Configured = desired
	cfg.ConfiguredAt = time.Now().Format(time.RFC3339)
	w.WriteHeader(http.StatusNoContent)
}

func (s *store) deployConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := s.devices[id]; !ok {
		writeErr(w, http.StatusNotFound, "device not found")
		return
	}
	depID := s.newIDLocked("cfgdep")
	dep := &mockDeployment{
		dep: mender.Deployment{
			ID:           depID,
			Name:         "configuration",
			ArtifactName: "configuration",
			Status:       "pending",
			Created:      time.Now(),
			DeviceCount:  1,
		},
		devices:  []*mockDeployDevice{{id: id, stage: 0}},
		isConfig: true,
	}
	s.deployments[depID] = dep
	s.depOrder = append([]string{depID}, s.depOrder...)
	if cfg := s.configs[id]; cfg != nil {
		cfg.DeploymentID = depID
	}
	writeJSON(w, http.StatusOK, map[string]string{"deployment_id": depID})
}

// --- artifact handlers ---

func (s *store) listArtifacts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.artifacts)
}

func (s *store) listReleases(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	releases := map[string]*mender.Release{}
	order := []string{}
	for _, a := range s.artifacts {
		rel, ok := releases[a.Name]
		if !ok {
			rel = &mender.Release{Name: a.Name, Modified: a.Modified}
			releases[a.Name] = rel
			order = append(order, a.Name)
		}
		rel.Artifacts = append(rel.Artifacts, a)
	}
	out := make([]mender.Release, 0, len(order))
	for _, n := range order {
		out = append(out, *releases[n])
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *store) uploadArtifact(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	name := "uploaded-artifact"
	var size int64
	if f, hdr, err := r.FormFile("artifact"); err == nil {
		defer f.Close()
		name = trimMenderExt(hdr.Filename)
		size = hdr.Size
	}
	if v := r.FormValue("size"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			size = n
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.artifacts = append(s.artifacts, mender.Artifact{
		ID:                    s.newIDLocked("art"),
		Name:                  name,
		DeviceTypesCompatible: []string{"raspberrypi4", "jetson-nano"},
		Size:                  size,
		Modified:              time.Now(),
	})
	w.Header().Set("Location", "/api/management/v1/deployments/artifacts/"+name)
	w.WriteHeader(http.StatusCreated)
}

func (s *store) deleteArtifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.artifacts {
		if a.ID == id {
			s.artifacts = append(s.artifacts[:i], s.artifacts[i+1:]...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	writeErr(w, http.StatusNotFound, "artifact not found")
}

// --- deployment handlers ---

func (s *store) listDeployments(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []mender.Deployment{}
	for _, id := range s.depOrder {
		d := s.deployments[id]
		if d.isConfig {
			continue // hide internal config deployments from the list view
		}
		out = append(out, d.dep)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *store) getDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.deployments[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, d.dep)
}

func (s *store) getDeploymentStats(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.deployments[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, d.dep.Stats)
}

func (s *store) getDeploymentDevices(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.deployments[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	out := make([]mender.DeploymentDevice, len(d.devices))
	for i, dev := range d.devices {
		out[i] = mender.DeploymentDevice{ID: dev.id, DeviceID: dev.id, Status: deployStages[dev.stage]}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *store) createDeployment(w http.ResponseWriter, r *http.Request) {
	var req mender.CreateDeploymentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if len(req.Devices) == 0 {
		writeErr(w, http.StatusBadRequest, "no devices")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	depID := s.newIDLocked("dep")
	devs := make([]*mockDeployDevice, len(req.Devices))
	for i, id := range req.Devices {
		devs[i] = &mockDeployDevice{id: id, stage: 0}
	}
	dep := &mockDeployment{
		dep: mender.Deployment{
			ID:           depID,
			Name:         req.Name,
			ArtifactName: req.ArtifactName,
			Status:       "pending",
			Created:      time.Now(),
			DeviceCount:  len(devs),
			Stats:        mender.DeploymentStats{Pending: len(devs)},
		},
		devices: devs,
	}
	s.deployments[depID] = dep
	s.depOrder = append([]string{depID}, s.depOrder...)
	w.Header().Set("Location", "/api/management/v1/deployments/deployments/"+depID)
	w.WriteHeader(http.StatusCreated)
}

func (s *store) abortDeployment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.deployments[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	d.dep.Status = "finished"
	fin := time.Now()
	d.dep.Finished = &fin
	for _, dev := range d.devices {
		if deployStages[dev.stage] != "success" {
			dev.stage = 0 // represent aborted-ish; stats will show pending=0/success=0
		}
	}
	d.dep.Stats = mender.DeploymentStats{Aborted: len(d.devices)}
	w.WriteHeader(http.StatusNoContent)
}

func trimMenderExt(name string) string {
	const ext = ".mender"
	if len(name) > len(ext) && name[len(name)-len(ext):] == ext {
		return name[:len(name)-len(ext)]
	}
	return name
}
