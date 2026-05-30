// Package mock provides an in-memory fake of the Mender Management API so
// lazymender can be developed and demoed without a real Mender environment.
//
// It implements the subset of endpoints used by internal/mender, seeds some
// devices/artifacts/deployments, and progresses deployments through their
// lifecycle over time so the live-refreshing UI shows real movement.
package mock

import (
	"net/http/httptest"
	"sync"
	"time"

	"github.com/scarydemon/lazymender/internal/mender"
)

// Server is a running mock API backed by an httptest.Server.
type Server struct {
	httptest *httptest.Server
	store    *store
	stopCh   chan struct{}
}

// URL returns the base URL the mock is listening on.
func (s *Server) URL() string { return s.httptest.URL }

// Close shuts the server and its background progression goroutine down.
func (s *Server) Close() {
	close(s.stopCh)
	s.httptest.Close()
}

// Start launches the mock server with seeded data and begins progressing
// deployments in the background. Call Close when finished.
func Start() *Server {
	st := newStore()
	srv := &Server{store: st, stopCh: make(chan struct{})}
	srv.httptest = httptest.NewServer(st.handler())
	go srv.progressLoop()
	return srv
}

// progressLoop advances in-flight deployments roughly once per second.
func (s *Server) progressLoop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-t.C:
			s.store.advance()
		}
	}
}

// --- in-memory model ---

type mockDevice struct {
	id         string
	authSetID  string
	deviceType string
	status     string // accepted | pending | rejected
	inventory  []mender.InventoryAttr
}

type mockDeployment struct {
	dep      mender.Deployment
	devices  []*mockDeployDevice
	isConfig bool
}

type mockDeployDevice struct {
	id    string
	stage int // index into deployStages
}

// deployStages is the lifecycle a device moves through during a deployment.
var deployStages = []string{"pending", "downloading", "installing", "rebooting", "success"}

type store struct {
	mu          sync.Mutex
	devices     map[string]*mockDevice
	deviceOrder []string
	artifacts   []mender.Artifact
	deployments map[string]*mockDeployment
	depOrder    []string // newest first
	configs     map[string]*mender.DeviceConfiguration
	nextID      int
}
