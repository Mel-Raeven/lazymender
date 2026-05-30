package mock

import (
	"fmt"
	"time"

	"github.com/scarydemon/lazymender/internal/mender"
)

func newStore() *store {
	s := &store{
		devices:     map[string]*mockDevice{},
		deployments: map[string]*mockDeployment{},
		configs:     map[string]*mender.DeviceConfiguration{},
	}
	s.seed()
	return s
}

func (s *store) newIDLocked(prefix string) string {
	s.nextID++
	return fmt.Sprintf("%s-%04d", prefix, s.nextID)
}

func attr(name, value, scope string) mender.InventoryAttr {
	return mender.InventoryAttr{Name: name, Value: value, Scope: scope}
}

func (s *store) addDevice(name, deviceType, status string) *mockDevice {
	id := s.newIDLocked("dev")
	d := &mockDevice{
		id:         id,
		authSetID:  s.newIDLocked("auth"),
		deviceType: deviceType,
		status:     status,
		inventory: []mender.InventoryAttr{
			attr("name", name, "tags"),
			attr("device_type", deviceType, "inventory"),
			attr("status", status, "identity"),
			attr("mender_client_version", "4.0.1", "inventory"),
			attr("ipv4_wlan0", "10.0.0."+id[len(id)-1:], "inventory"),
		},
	}
	s.devices[id] = d
	s.deviceOrder = append(s.deviceOrder, id)
	return d
}

func (s *store) seed() {
	// A mix of accepted and pending robots.
	s.addDevice("robot-aurora", "raspberrypi4", "accepted")
	s.addDevice("robot-borealis", "raspberrypi4", "accepted")
	s.addDevice("robot-comet", "jetson-nano", "accepted")
	s.addDevice("robot-dusk", "raspberrypi4", "pending")
	s.addDevice("robot-eclipse", "jetson-nano", "pending")

	// Pre-seed configuration for an accepted device.
	for _, id := range s.deviceOrder {
		s.configs[id] = &mender.DeviceConfiguration{
			Configured: map[string]string{},
			Reported:   map[string]string{},
		}
	}

	// Some artifacts / releases.
	now := time.Now()
	s.artifacts = []mender.Artifact{
		{
			ID:                    s.newIDLocked("art"),
			Name:                  "robot-os-v2.3",
			Description:           "Base OS image",
			DeviceTypesCompatible: []string{"raspberrypi4"},
			Size:                  256 << 20,
			Signed:                true,
			Modified:              now.Add(-72 * time.Hour),
		},
		{
			ID:                    s.newIDLocked("art"),
			Name:                  "docker-app-v1.4",
			Description:           "Docker compose application",
			DeviceTypesCompatible: []string{"raspberrypi4", "jetson-nano"},
			Size:                  48 << 20,
			Signed:                false,
			Modified:              now.Add(-12 * time.Hour),
		},
	}

	// A finished historical deployment.
	dep := &mockDeployment{
		dep: mender.Deployment{
			ID:           s.newIDLocked("dep"),
			Name:         "robot-os-v2.3",
			ArtifactName: "robot-os-v2.3",
			Status:       "finished",
			Created:      now.Add(-6 * time.Hour),
			DeviceCount:  2,
			Stats:        mender.DeploymentStats{Success: 2},
		},
		devices: []*mockDeployDevice{
			{id: s.deviceOrder[0], stage: len(deployStages) - 1},
			{id: s.deviceOrder[1], stage: len(deployStages) - 1},
		},
	}
	fin := now.Add(-5 * time.Hour)
	dep.dep.Finished = &fin
	s.deployments[dep.dep.ID] = dep
	s.depOrder = append([]string{dep.dep.ID}, s.depOrder...)
}

// advance progresses every in-flight deployment by one lifecycle stage.
func (s *store) advance() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, id := range s.depOrder {
		d := s.deployments[id]
		if d.dep.Status == "finished" {
			continue
		}
		allDone := true
		for _, dev := range d.devices {
			if dev.stage < len(deployStages)-1 {
				dev.stage++
				allDone = false
			}
		}
		s.recomputeStatsLocked(d)
		if allDone {
			d.dep.Status = "finished"
			fin := time.Now()
			d.dep.Finished = &fin
			// When a config deployment finishes, copy desired -> reported.
			if d.isConfig && len(d.devices) > 0 {
				if cfg := s.configs[d.devices[0].id]; cfg != nil {
					cfg.Reported = cloneMap(cfg.Configured)
					cfg.ReportedAt = time.Now().Format(time.RFC3339)
				}
			}
		} else {
			d.dep.Status = "inprogress"
		}
	}
}

func (s *store) recomputeStatsLocked(d *mockDeployment) {
	var st mender.DeploymentStats
	for _, dev := range d.devices {
		switch deployStages[dev.stage] {
		case "success":
			st.Success++
		case "pending":
			st.Pending++
		case "downloading":
			st.Downloading++
		case "installing":
			st.Installing++
		case "rebooting":
			st.Rebooting++
		}
	}
	d.dep.Stats = st
}

func cloneMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
