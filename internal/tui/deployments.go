package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/scarydemon/lazymender/internal/mender"
)

// deploymentOutcome describes a deployment's effective result. Mender's status
// field is only pending/inprogress/finished, so — like the Mender web UI — we
// derive the success/failure result from the per-device statistics.
func deploymentOutcome(d mender.Deployment) (label, statusKey string, style lipgloss.Style) {
	switch d.Status {
	case "finished":
		switch {
		case d.Stats.Failure > 0:
			return "failed", "failure", errStyle
		case d.Stats.Success > 0:
			return "finished", "success", okStyle
		default:
			// Finished with no successes or failures (e.g. all noartifact).
			return "finished", "noartifact", warnStyle
		}
	case "inprogress":
		return "in progress", "inprogress", warnStyle
	case "pending":
		return "pending", "pending", warnStyle
	default:
		return d.Status, d.Status, statusColor(d.Status)
	}
}

type deploymentsScreen struct {
	client *mender.Client

	list        itemList
	deployments []mender.Deployment
	loading     bool

	// form is non-nil while creating a new deployment.
	form *deployForm

	// detail of the currently selected deployment (lazily loaded + live).
	detail     *mender.Deployment
	detDevices []mender.DeploymentDevice
	detWant    string
}

type deploymentsLoadedMsg struct {
	deployments []mender.Deployment
	err         error
}

type deploymentCreatedMsg struct {
	err error
}

type deployReleasesLoadedMsg struct {
	names []string
	err   error
}

type deployDevicesLoadedMsg struct {
	devices []mender.InventoryDevice
	err     error
}

type deploymentDetailMsg struct {
	dep     *mender.Deployment
	devices []mender.DeploymentDevice
	err     error
}

type deploymentAbortedMsg struct{ err error }

// deploymentTickMsg drives live refresh of the open deployment detail.
type deploymentTickMsg struct{ id string }

func newDeploymentsScreen(client *mender.Client) *deploymentsScreen {
	s := &deploymentsScreen{client: client, loading: true}
	s.list.active = true
	return s
}

func (s *deploymentsScreen) ListTitle() string {
	return fmt.Sprintf("Deployments (%d)", len(s.deployments))
}

func (s *deploymentsScreen) MainTitle() string { return "Details" }

func (s *deploymentsScreen) FullWidth() bool { return false }

func (s *deploymentsScreen) HelpKeys() string {
	if s.form != nil {
		return "tab move · ←/→ pick artifact · space select device · ctrl+a all · enter create · esc cancel"
	}
	return "↑/↓ move · n new · b abort · R refresh"
}

func (s *deploymentsScreen) Capturing() bool { return s.form != nil }

func (s *deploymentsScreen) Init() tea.Cmd { return s.load() }

func (s *deploymentsScreen) load() tea.Cmd {
	s.loading = true
	client := s.client
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		deps, err := client.ListDeployments(ctx, 1, 100)
		if err != nil {
			return deploymentsLoadedMsg{err: err}
		}
		enrichDeploymentStats(ctx, client, deps)
		return deploymentsLoadedMsg{deployments: deps}
	}
}

// enrichDeploymentStats fills in per-deployment statistics in place. The list
// endpoint returns zeroed stats, so we fetch real numbers from each
// deployment's /statistics endpoint with bounded concurrency. Individual
// failures are ignored — a missing stat just leaves that row's stats zeroed.
func enrichDeploymentStats(ctx context.Context, client *mender.Client, deps []mender.Deployment) {
	const workers = 6
	if len(deps) == 0 {
		return
	}

	idx := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				stats, err := client.GetDeploymentStatistics(ctx, deps[i].ID)
				if err == nil {
					deps[i].Stats = stats
				}
			}
		}()
	}
	for i := range deps {
		idx <- i
	}
	close(idx)
	wg.Wait()
}

// loadFormData fetches the releases and accepted devices the new-deployment
// form picks from.
func (s *deploymentsScreen) loadFormData() tea.Cmd {
	client := s.client
	releases := func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		rels, err := client.ListReleases(ctx, 1, 200)
		names := make([]string, 0, len(rels))
		for _, r := range rels {
			if r.Name != "" {
				names = append(names, r.Name)
			}
		}
		return deployReleasesLoadedMsg{names: names, err: err}
	}
	devices := func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		devs, err := client.ListInventoryDevices(ctx, "accepted", 1, 500)
		return deployDevicesLoadedMsg{devices: devs, err: err}
	}
	return tea.Batch(releases, devices)
}

func (s *deploymentsScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case deploymentsLoadedMsg:
		s.loading = false
		if msg.err != nil {
			return StatusCmd("load deployments: "+errText(msg.err), true)
		}
		s.deployments = msg.deployments
		s.rebuild()
		return s.syncDetail()

	case deploymentCreatedMsg:
		if msg.err != nil {
			return StatusCmd("create deployment: "+errText(msg.err), true)
		}
		return tea.Batch(s.load(), StatusCmd("deployment created", false))

	case deployReleasesLoadedMsg:
		if msg.err != nil {
			return StatusCmd("load artifacts: "+errText(msg.err), true)
		}
		if s.form != nil {
			s.form.setArtifacts(msg.names)
		}
		return nil

	case deployDevicesLoadedMsg:
		if msg.err != nil {
			return StatusCmd("load devices: "+errText(msg.err), true)
		}
		if s.form != nil {
			s.form.setDevices(msg.devices)
		}
		return nil

	case deploymentAbortedMsg:
		if msg.err != nil {
			return StatusCmd("abort: "+errText(msg.err), true)
		}
		return tea.Batch(s.load(), StatusCmd("deployment aborted", false))

	case deploymentDetailMsg:
		if msg.err != nil {
			return StatusCmd("load detail: "+errText(msg.err), true)
		}
		s.detail, s.detDevices = msg.dep, msg.devices
		if msg.dep != nil && msg.dep.Status != "finished" {
			return tickCmd(4*time.Second, deploymentTickMsg{id: msg.dep.ID})
		}
		return nil

	case deploymentTickMsg:
		if s.detail != nil && s.detail.ID == msg.id && s.detail.Status != "finished" {
			if sel := s.selected(); sel != nil && sel.ID == msg.id {
				return s.loadDetail(msg.id)
			}
		}
		return nil

	case tea.KeyMsg:
		return s.handleKey(msg)
	}
	return nil
}

func (s *deploymentsScreen) handleKey(msg tea.KeyMsg) tea.Cmd {
	if s.form != nil {
		switch msg.String() {
		case "esc":
			s.form = nil
			return nil
		case "enter":
			name, ids, err := s.form.validate()
			if err != nil {
				s.form.err = errText(err)
				return nil
			}
			s.form = nil
			return s.create(name, ids)
		}
		s.form.update(msg.String())
		return nil
	}

	switch msg.String() {
	case "up", "k":
		s.list.moveUp()
		return s.syncDetail()
	case "down", "j":
		s.list.moveDown()
		return s.syncDetail()
	case "n":
		s.form = newDeployForm()
		return s.loadFormData()
	case "b":
		return s.abort()
	case "R":
		return s.load()
	}
	return nil
}

func (s *deploymentsScreen) selected() *mender.Deployment {
	i := s.list.index()
	if i < 0 || i >= len(s.deployments) {
		return nil
	}
	return &s.deployments[i]
}

// syncDetail loads the detail of the selected deployment if it changed.
func (s *deploymentsScreen) syncDetail() tea.Cmd {
	sel := s.selected()
	if sel == nil {
		s.detail, s.detDevices, s.detWant = nil, nil, ""
		return nil
	}
	if s.detWant == sel.ID {
		return nil
	}
	s.detWant = sel.ID
	s.detail, s.detDevices = nil, nil
	return s.loadDetail(sel.ID)
}

// create starts a deployment of artifactName. When ids is empty it targets all
// currently accepted devices; otherwise it targets exactly the given devices.
func (s *deploymentsScreen) create(artifactName string, ids []string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		if len(ids) == 0 {
			devs, err := s.client.ListInventoryDevices(ctx, "accepted", 1, 500)
			if err != nil {
				return deploymentCreatedMsg{err: err}
			}
			if len(devs) == 0 {
				return deploymentCreatedMsg{err: fmt.Errorf("no accepted devices to deploy to")}
			}
			ids = make([]string, len(devs))
			for i, d := range devs {
				ids[i] = d.ID
			}
		}
		_, err := s.client.CreateDeployment(ctx, mender.CreateDeploymentRequest{
			Name:         artifactName,
			ArtifactName: artifactName,
			Devices:      ids,
		})
		return deploymentCreatedMsg{err: err}
	}
}

func (s *deploymentsScreen) abort() tea.Cmd {
	d := s.selected()
	if d == nil {
		return nil
	}
	id := d.ID
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		return deploymentAbortedMsg{err: s.client.AbortDeployment(ctx, id)}
	}
}

func (s *deploymentsScreen) loadDetail(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		dep, err := s.client.GetDeployment(ctx, id)
		if err != nil {
			return deploymentDetailMsg{err: err}
		}
		// Stats are served from a separate endpoint on current Mender API
		// versions; the deployment object itself returns them zeroed.
		if stats, serr := s.client.GetDeploymentStatistics(ctx, id); serr == nil {
			dep.Stats = stats
		}
		devs, err := s.client.ListDeploymentDevices(ctx, id)
		return deploymentDetailMsg{dep: dep, devices: devs, err: err}
	}
}

func (s *deploymentsScreen) rebuild() {
	rows := make([]listRow, len(s.deployments))
	for i, d := range s.deployments {
		_, statusKey, _ := deploymentOutcome(d)
		rows[i] = listRow{
			label:  d.Name,
			status: statusKey,
			meta:   fmt.Sprintf("%d/%d", d.Stats.Success, d.DeviceCount),
		}
	}
	s.list.setRows(rows)
}

func (s *deploymentsScreen) ListView(w, h int) string {
	s.list.setHeight(h)
	if s.loading && len(s.deployments) == 0 {
		return muted.Render("loading deployments…")
	}
	if len(s.deployments) == 0 {
		return muted.Render("no deployments —\npress n to create one")
	}
	return s.list.render(w)
}

func (s *deploymentsScreen) MainView(w, h int) string {
	if s.form != nil {
		return s.form.view(w, h)
	}

	d := s.selected()
	if d == nil {
		return muted.Render("select a deployment")
	}
	// Prefer the live detail when it matches the selection.
	if s.detail != nil && s.detail.ID == d.ID {
		d = s.detail
	}

	var b strings.Builder
	outcomeLabel, _, outcomeStyle := deploymentOutcome(*d)
	fmt.Fprintf(&b, "%s  %s\n", bold.Render(d.Name), outcomeStyle.Render("["+outcomeLabel+"]"))
	b.WriteString(kv("artifact", text.Render(d.ArtifactName), 9) + "\n")
	b.WriteString(kv("created", text.Render(d.Created.Format("2006-01-02 15:04:05")), 9) + "\n\n")

	b.WriteString(progressBar(d.Stats, d.DeviceCount, w) + "\n\n")

	st := d.Stats
	b.WriteString(section("Outcomes") + "\n")
	b.WriteString("  " + okStyle.Render(fmt.Sprintf("success %d", st.Success)) +
		"   " + errStyle.Render(fmt.Sprintf("failure %d", st.Failure)) + "\n")
	b.WriteString("  " + muted.Render(fmt.Sprintf("pending %d", st.Pending)) +
		"   " + warnStyle.Render(fmt.Sprintf("in-progress %d", st.Downloading+st.Installing+st.Rebooting)) +
		"   " + muted.Render(fmt.Sprintf("noartifact %d", st.NoArtifact)) + "\n\n")

	b.WriteString(section("Devices") + "\n")
	for _, dev := range s.detDevices {
		id := dev.DeviceID
		if id == "" {
			id = dev.ID
		}
		b.WriteString("  " + statusDot(dev.Status) + " " +
			fitLine(text.Render(id), max(8, w-16)) + " " + statusColor(dev.Status).Render(dev.Status) + "\n")
	}
	if len(s.detDevices) == 0 {
		b.WriteString(muted.Render("  (no devices yet)") + "\n")
	}

	if d.Status != "finished" {
		b.WriteString("\n" + accent.Render("● live") + muted.Render(" · refreshing every 4s"))
	}
	return clampHeight(b.String(), h)
}

// progressBar renders a compact success/fail/remaining bar.
func progressBar(st mender.DeploymentStats, total, w int) string {
	if total <= 0 {
		return muted.Render("no devices")
	}
	barW := clamp(w-8, 10, 40)
	done := st.Success + st.Failure + st.NoArtifact + st.AlreadyInst
	filled := done * barW / total
	if filled > barW {
		filled = barW
	}
	failPart := st.Failure * barW / total
	okPart := filled - failPart
	if okPart < 0 {
		okPart = 0
	}
	bar := okStyle.Render(strings.Repeat("█", okPart)) +
		errStyle.Render(strings.Repeat("█", failPart)) +
		muted.Render(strings.Repeat("░", barW-filled))
	pct := done * 100 / total
	return bar + fmt.Sprintf(" %d%%", pct)
}
