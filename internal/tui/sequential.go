package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mender"
	"github.com/scarydemon/lazymender/internal/workflow"
)

type seqStage int

const (
	seqPick seqStage = iota
	seqRunning
	seqDone
)

// seqFocus tracks which pane the cursor controls during seqPick.
type seqFocus int

const (
	focusDevices seqFocus = iota
	focusProfiles
)

const seqDoneStep workflow.Step = "__done__"

type sequentialScreen struct {
	client *mender.Client
	cfg    *config.Config
	runner *workflow.Runner

	stage seqStage
	focus seqFocus

	// device selection
	devList    itemList
	devices    []mender.InventoryDevice
	devLoading bool
	deviceID   string
	deviceName string

	profileIdx int

	// releases holds available artifact/release names for the picker.
	releases []string

	// form is non-nil while the user is creating or editing a profile.
	form *profileForm

	states map[workflow.Step]workflow.State
	log    []string
	runErr error

	spin   spinner.Model
	events chan workflow.Event
	cancel context.CancelFunc
}

type seqEventMsg struct{ ev workflow.Event }

type seqDevicesLoadedMsg struct {
	devices []mender.InventoryDevice
	err     error
}

type seqReleasesLoadedMsg struct {
	releases []mender.Release
	err      error
}

func newSequentialScreen(client *mender.Client, cfg *config.Config) *sequentialScreen {
	sp := spinner.New()
	sp.Spinner = spinner.Line
	s := &sequentialScreen{
		client:     client,
		cfg:        cfg,
		runner:     workflow.NewRunner(client),
		stage:      seqPick,
		focus:      focusDevices,
		states:     map[workflow.Step]workflow.State{},
		spin:       sp,
		devLoading: true,
	}
	s.devList.active = true
	return s
}

func (s *sequentialScreen) ListTitle() string { return "" }

func (s *sequentialScreen) MainTitle() string { return "Sequential Deploy" }

func (s *sequentialScreen) FullWidth() bool { return true }

func (s *sequentialScreen) HelpKeys() string {
	if s.form != nil {
		return "tab/↑↓ move · ←/→ pick artifact · ctrl+a add · ctrl+d remove · enter save · esc cancel"
	}
	switch s.stage {
	case seqRunning:
		return "running… · esc cancel"
	case seqDone:
		return "enter run again · esc reset"
	default:
		return "tab switch pane · ↑/↓ select · enter start · n new · e edit · x delete · R refresh"
	}
}

func (s *sequentialScreen) Capturing() bool { return s.form != nil }

func (s *sequentialScreen) Init() tea.Cmd { return tea.Batch(s.loadDevices(), s.loadReleases()) }

func (s *sequentialScreen) loadReleases() tea.Cmd {
	client := s.client
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		rels, err := client.ListReleases(ctx, 1, 200)
		return seqReleasesLoadedMsg{releases: rels, err: err}
	}
}

func (s *sequentialScreen) loadDevices() tea.Cmd {
	s.devLoading = true
	client := s.client
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		devs, err := client.ListInventoryDevices(ctx, "", 1, 200)
		return seqDevicesLoadedMsg{devices: devs, err: err}
	}
}

func (s *sequentialScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case switchToSequentialMsg:
		s.deviceID = msg.deviceID
		s.deviceName = msg.deviceName
		if s.stage != seqRunning {
			s.stage = seqPick
		}
		// Re-position the cursor on the preselected device if it's loaded.
		if len(s.devices) > 0 {
			s.setDevices(s.devices)
		}
		return nil

	case seqDevicesLoadedMsg:
		s.devLoading = false
		if msg.err != nil {
			return StatusCmd("load devices: "+errText(msg.err), true)
		}
		s.setDevices(msg.devices)
		return nil

	case seqReleasesLoadedMsg:
		if msg.err != nil {
			return StatusCmd("load artifacts: "+errText(msg.err), true)
		}
		s.releases = s.releases[:0]
		for _, r := range msg.releases {
			if r.Name != "" {
				s.releases = append(s.releases, r.Name)
			}
		}
		// Refresh an open form's picker with the freshly loaded names.
		if s.form != nil {
			s.form.setArtifacts(s.releases)
		}
		return nil

	case seqEventMsg:
		return s.handleEvent(msg.ev)

	case spinner.TickMsg:
		if s.stage == seqRunning {
			var cmd tea.Cmd
			s.spin, cmd = s.spin.Update(msg)
			return cmd
		}
		return nil

	case tea.KeyMsg:
		return s.handleKey(msg)
	}
	// Forward any other messages (e.g. cursor blink) to an open form.
	if s.form != nil {
		return s.form.update(msg)
	}
	return nil
}

// setDevices filters the inventory to accepted devices (the workflow requires
// an already-accepted device) and rebuilds the picker, preserving the current
// selection where possible.
func (s *sequentialScreen) setDevices(devs []mender.InventoryDevice) {
	var accepted []mender.InventoryDevice
	for _, d := range devs {
		if strings.EqualFold(d.Status(), "accepted") {
			accepted = append(accepted, d)
		}
	}
	s.devices = accepted

	rows := make([]listRow, len(accepted))
	for i, d := range accepted {
		rows[i] = listRow{label: d.Name(), status: d.Status(), meta: d.DeviceType()}
	}
	s.devList.setRows(rows)

	// Keep the cursor on the currently selected device if it's still present.
	if s.deviceID != "" {
		for i, d := range accepted {
			if d.ID == s.deviceID {
				s.devList.cursor = i
				s.devList.clampOffset()
				return
			}
		}
	}
	// Otherwise default the selection to the highlighted row.
	if len(accepted) > 0 && s.stage == seqPick {
		s.syncDeviceFromList()
	}
}

// syncDeviceFromList sets the active device to whatever the picker highlights.
func (s *sequentialScreen) syncDeviceFromList() {
	i := s.devList.index()
	if i < 0 || i >= len(s.devices) {
		s.deviceID, s.deviceName = "", ""
		return
	}
	s.deviceID = s.devices[i].ID
	s.deviceName = s.devices[i].Name()
}

func (s *sequentialScreen) handleKey(msg tea.KeyMsg) tea.Cmd {
	if s.form != nil {
		return s.handleFormKey(msg)
	}

	switch s.stage {
	case seqRunning:
		if msg.String() == "esc" && s.cancel != nil {
			s.cancel()
		}
		return nil
	case seqDone:
		switch msg.String() {
		case "enter":
			return s.start()
		case "esc":
			s.reset()
		}
		return nil
	}

	// seqPick
	switch msg.String() {
	case "tab", "left", "right", "h", "l":
		if s.focus == focusDevices {
			s.focus = focusProfiles
		} else {
			s.focus = focusDevices
		}
	case "up", "k":
		if s.focus == focusDevices {
			s.devList.moveUp()
			s.syncDeviceFromList()
		} else if s.profileIdx > 0 {
			s.profileIdx--
		}
	case "down", "j":
		if s.focus == focusDevices {
			s.devList.moveDown()
			s.syncDeviceFromList()
		} else if s.profileIdx < len(s.cfg.Profiles)-1 {
			s.profileIdx++
		}
	case "R":
		return tea.Batch(s.loadDevices(), s.loadReleases())
	case "n":
		s.form = newProfileForm(s.releases)
		return tea.Batch(textinput.Blink, s.loadReleases())
	case "e":
		return s.editProfile()
	case "x":
		return s.deleteProfile()
	case "enter":
		return s.start()
	}
	return nil
}

// editProfile opens the form prefilled with the highlighted profile.
func (s *sequentialScreen) editProfile() tea.Cmd {
	if len(s.cfg.Profiles) == 0 {
		return StatusCmd("no profile to edit — press n to create one", true)
	}
	s.form = editProfileForm(s.profileIdx, s.cfg.Profiles[s.profileIdx], s.releases)
	return tea.Batch(textinput.Blink, s.loadReleases())
}

// handleFormKey processes input while the create/edit form is open.
func (s *sequentialScreen) handleFormKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		s.form = nil
		return nil
	case "enter":
		p := s.form.build()
		if s.form.editing {
			if err := s.cfg.UpdateProfile(s.form.editIdx, p); err != nil {
				s.form.err = errText(err)
				return nil
			}
			s.profileIdx = s.form.editIdx
			s.form = nil
			return StatusCmd("profile "+p.Name+" updated", false)
		}
		if err := s.cfg.AddProfile(p); err != nil {
			s.form.err = errText(err)
			return nil
		}
		s.profileIdx = len(s.cfg.Profiles) - 1
		s.form = nil
		return StatusCmd("profile "+p.Name+" created", false)
	}
	return s.form.update(msg)
}

// deleteProfile removes the highlighted profile and persists profiles.toml.
func (s *sequentialScreen) deleteProfile() tea.Cmd {
	if len(s.cfg.Profiles) == 0 {
		return StatusCmd("no profile to delete", true)
	}
	name := s.cfg.Profiles[s.profileIdx].Name
	if err := s.cfg.DeleteProfile(s.profileIdx); err != nil {
		return StatusCmd("delete profile: "+errText(err), true)
	}
	if s.profileIdx >= len(s.cfg.Profiles) {
		s.profileIdx = max(0, len(s.cfg.Profiles)-1)
	}
	return StatusCmd("profile "+name+" deleted", false)
}

func (s *sequentialScreen) start() tea.Cmd {
	if s.deviceID == "" {
		return StatusCmd("select a device first (↑/↓ in the Devices pane)", true)
	}
	if len(s.cfg.Profiles) == 0 {
		return StatusCmd("no profiles yet — press n to create one", true)
	}
	profile := s.cfg.Profiles[s.profileIdx]

	s.stage = seqRunning
	s.runErr = nil
	s.log = s.log[:0]
	s.states = map[workflow.Step]workflow.State{}
	for _, st := range workflow.Steps {
		s.states[st] = workflow.StatePending
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.events = make(chan workflow.Event, 32)
	ch := s.events

	go func() {
		err := s.runner.Run(ctx, s.deviceID, profile, func(ev workflow.Event) {
			ch <- ev
		})
		ch <- workflow.Event{Step: seqDoneStep, Err: err}
		close(ch)
	}()

	return tea.Batch(waitForSeqEvent(ch), s.spin.Tick)
}

func waitForSeqEvent(ch chan workflow.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return seqEventMsg{ev: ev}
	}
}

func (s *sequentialScreen) handleEvent(ev workflow.Event) tea.Cmd {
	if ev.Step == seqDoneStep {
		s.stage = seqDone
		s.runErr = ev.Err
		if s.cancel != nil {
			s.cancel()
			s.cancel = nil
		}
		if ev.Err != nil {
			return StatusCmd("sequential deploy failed", true)
		}
		return StatusCmd("sequential deploy complete", false)
	}

	s.states[ev.Step] = ev.State
	line := string(ev.Step)
	if ev.Message != "" {
		line += " — " + ev.Message
	}
	if ev.Err != nil {
		line += " — " + ev.Err.Error()
	}
	s.log = append(s.log, line)
	if len(s.log) > 200 {
		s.log = s.log[len(s.log)-200:]
	}
	return waitForSeqEvent(s.events)
}

func (s *sequentialScreen) reset() {
	s.stage = seqPick
	s.runErr = nil
	s.log = nil
	s.states = map[workflow.Step]workflow.State{}
}

// ListView is unused (full-width screen).
func (s *sequentialScreen) ListView(w, h int) string { return "" }

func (s *sequentialScreen) MainView(w, h int) string {
	if s.form != nil {
		return clampHeight(s.form.view(w), h)
	}
	if s.stage == seqPick {
		return s.pickView(w, h)
	}
	return s.runView(w, h)
}

// pickView shows the device + profile pickers side by side.
func (s *sequentialScreen) pickView(w, h int) string {
	var b strings.Builder
	b.WriteString(muted.Render("Pick a device and a profile, then press enter to run the config → deploy workflow.") + "\n\n")

	switch {
	case len(s.devices) == 0 && !s.devLoading:
		b.WriteString(warnStyle.Render("⚠ no accepted devices") + "  " +
			muted.Render("accept one in Devices (1) first") + "\n\n")
	case len(s.cfg.Profiles) == 0:
		b.WriteString(warnStyle.Render("⚠ no profiles") + "  " +
			muted.Render("press n to create one") + "\n\n")
	case s.deviceID != "":
		summary := bold.Render(s.deviceName) + muted.Render("  ·  ") + bold.Render(s.cfg.Profiles[s.profileIdx].Name)
		b.WriteString(kv("selected", summary, 9) + "\n\n")
	default:
		b.WriteString("\n")
	}

	visRows := h - 6
	if visRows < 3 {
		visRows = 3
	}

	left := s.devicesColumn(visRows)
	right := s.profilesColumn()

	colW := (w - 3) / 2
	if colW < 18 {
		// Narrow: stack vertically.
		b.WriteString(left + "\n\n" + right)
		return clampHeight(b.String(), h)
	}
	leftBlock := lipgloss.NewStyle().Width(colW).Render(left)
	rightBlock := lipgloss.NewStyle().Width(w - colW - 3).Render(right)
	cols := lipgloss.JoinHorizontal(lipgloss.Top, leftBlock, "   ", rightBlock)
	b.WriteString(cols)
	return clampHeight(b.String(), h)
}

// runView shows the selected device, step progress and the log while a deploy
// is running or after it has finished.
func (s *sequentialScreen) runView(w, h int) string {
	var b strings.Builder
	if s.deviceID == "" {
		b.WriteString(warnStyle.Render("⚠ no device selected") + "\n\n")
	} else {
		b.WriteString(kv("device", bold.Render(s.deviceName)+"  "+muted.Render("("+s.deviceID+")"), 9) + "\n\n")
	}

	left := s.profilesColumn()
	right := s.progressColumn()

	colW := (w - 3) / 2
	if colW < 16 {
		b.WriteString(left + "\n\n" + right)
		return clampHeight(b.String(), h)
	}
	leftBlock := lipgloss.NewStyle().Width(colW).Render(left)
	rightBlock := lipgloss.NewStyle().Width(w - colW - 3).Render(right)
	cols := lipgloss.JoinHorizontal(lipgloss.Top, leftBlock, "   ", rightBlock)
	b.WriteString(cols)
	b.WriteString("\n\n" + s.logView(w))
	return clampHeight(b.String(), h)
}

func (s *sequentialScreen) devicesColumn(rows int) string {
	var b strings.Builder
	header := section("Devices")
	if s.focus == focusDevices {
		header += " " + accent.Render("◀")
	}
	b.WriteString(header + "\n")

	if s.devLoading && len(s.devices) == 0 {
		b.WriteString(muted.Render("loading devices…"))
		return b.String()
	}
	if len(s.devices) == 0 {
		b.WriteString(warnStyle.Render("no accepted devices") + "\n")
		b.WriteString(muted.Render("accept one in Devices (1)"))
		return b.String()
	}

	s.devList.active = s.focus == focusDevices
	s.devList.setHeight(max(1, rows))
	b.WriteString(s.devList.render(s.devListWidth()))
	return b.String()
}

// devListWidth bounds the rendered list width; the wrapping column already
// constrains the final width, so this just keeps rows from over-padding.
func (s *sequentialScreen) devListWidth() int { return 44 }

func (s *sequentialScreen) profilesColumn() string {
	var b strings.Builder
	header := section("Profiles")
	if s.stage == seqPick && s.focus == focusProfiles {
		header += " " + accent.Render("◀")
	}
	b.WriteString(header + "\n")
	if len(s.cfg.Profiles) == 0 {
		b.WriteString(warnStyle.Render("no profiles yet") + "\n")
		b.WriteString(muted.Render("press ") + accent.Render("n") + muted.Render(" to create one") + "\n")
		return b.String()
	}
	focused := s.stage == seqPick && s.focus == focusProfiles
	for i, p := range s.cfg.Profiles {
		bar := " "
		name := text.Render(p.Name)
		if i == s.profileIdx {
			if focused {
				bar = accent.Render("▌")
				name = lipgloss.NewStyle().Bold(true).Foreground(colorAccent).Render(p.Name)
			} else {
				bar = muted.Render("▌")
				name = bold.Render(p.Name)
			}
		}
		b.WriteString(fmt.Sprintf("%s %s\n", bar, name))
		b.WriteString("   " + muted.Render(fmt.Sprintf("artifact=%s · %d config key(s)", p.ArtifactName, len(p.Config))) + "\n")
	}
	if s.stage == seqPick {
		hint := muted.Render("n new · e edit · x delete")
		if s.deviceID != "" {
			hint = accent.Render("enter") + muted.Render(" start · n new · e edit · x delete")
		}
		b.WriteString("\n" + hint)
	}
	return b.String()
}

func (s *sequentialScreen) progressColumn() string {
	var b strings.Builder
	b.WriteString(section("Progress") + "\n")
	if s.stage == seqPick {
		b.WriteString(muted.Render("not started"))
		return b.String()
	}
	for _, st := range workflow.Steps {
		b.WriteString(s.stepLine(st, s.states[st]) + "\n")
	}
	if s.runErr != nil {
		b.WriteString("\n" + errStyle.Render("✗ FAILED: "+s.runErr.Error()))
	} else if s.stage == seqDone {
		b.WriteString("\n" + okStyle.Render("✓ all steps completed"))
	}
	return b.String()
}

func (s *sequentialScreen) stepLine(step workflow.Step, state workflow.State) string {
	var icon string
	style := muted
	switch state {
	case workflow.StateRunning:
		return warnStyle.Render(s.spin.View()+" ") + warnStyle.Render(string(step))
	case workflow.StateSuccess:
		icon, style = "✓", okStyle
	case workflow.StateFailed:
		icon, style = "✗", errStyle
	default:
		icon = "○"
	}
	return style.Render(icon + " " + string(step))
}

func (s *sequentialScreen) logView(w int) string {
	if len(s.log) == 0 {
		return ""
	}
	n := 6
	start := 0
	if len(s.log) > n {
		start = len(s.log) - n
	}
	var b strings.Builder
	b.WriteString(section("Log") + "\n")
	for _, l := range s.log[start:] {
		b.WriteString(muted.Render(truncate("  "+l, w)) + "\n")
	}
	return b.String()
}
