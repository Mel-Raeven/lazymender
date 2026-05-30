package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/scarydemon/lazymender/internal/mender"
)

type devicesScreen struct {
	client *mender.Client

	list    itemList
	all     []mender.InventoryDevice
	shown   []mender.InventoryDevice
	loading bool

	filter    textinput.Model
	filtering bool

	// pendingAction is the device action awaiting y/n confirmation
	// ("accept", "reject" or "dismiss"); empty when none is pending.
	pendingAction string

	// cfgCache holds lazily-loaded device configuration keyed by device ID.
	cfgCache map[string]*mender.DeviceConfiguration
	cfgWant  string // device ID whose config we last requested
}

// --- messages ---

type devicesLoadedMsg struct {
	devices []mender.InventoryDevice
	err     error
}

type deviceActionMsg struct {
	text string
	err  error
}

type deviceConfigMsg struct {
	id  string
	cfg *mender.DeviceConfiguration
}

func newDevicesScreen(client *mender.Client) *devicesScreen {
	fi := textinput.New()
	fi.Placeholder = "filter by name / type / id"
	fi.Prompt = "/ "

	s := &devicesScreen{
		client:   client,
		filter:   fi,
		loading:  true,
		cfgCache: map[string]*mender.DeviceConfiguration{},
	}
	s.list.active = true
	return s
}

func (s *devicesScreen) ListTitle() string {
	return fmt.Sprintf("Devices (%d)", len(s.shown))
}

func (s *devicesScreen) MainTitle() string { return "Details" }

func (s *devicesScreen) FullWidth() bool { return false }

func (s *devicesScreen) HelpKeys() string {
	if s.filtering {
		return "enter apply · esc cancel"
	}
	if s.pendingAction != "" {
		return "y confirm " + s.pendingAction + " · n cancel"
	}
	return "↑/↓ move · a accept · r reject · d dismiss · s sequential · / filter · R refresh"
}

func (s *devicesScreen) Capturing() bool { return s.filtering }

func (s *devicesScreen) Init() tea.Cmd { return s.load() }

func (s *devicesScreen) load() tea.Cmd {
	s.loading = true
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		devs, err := s.client.ListInventoryDevices(ctx, "", 1, 200)
		return devicesLoadedMsg{devices: devs, err: err}
	}
}

func (s *devicesScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case devicesLoadedMsg:
		s.loading = false
		if msg.err != nil {
			return StatusCmd("load devices: "+errText(msg.err), true)
		}
		s.all = msg.devices
		s.applyFilter()
		return s.ensureConfig()

	case deviceActionMsg:
		cmd := s.load()
		if msg.err != nil {
			return StatusCmd(msg.text+": "+errText(msg.err), true)
		}
		return tea.Batch(cmd, StatusCmd(msg.text, false))

	case deviceConfigMsg:
		s.cfgCache[msg.id] = msg.cfg
		return nil

	case tea.KeyMsg:
		return s.handleKey(msg)
	}
	return nil
}

func (s *devicesScreen) handleKey(msg tea.KeyMsg) tea.Cmd {
	if s.filtering {
		switch msg.String() {
		case "enter", "esc":
			s.filtering = false
			s.filter.Blur()
			if msg.String() == "esc" {
				s.filter.SetValue("")
			}
			s.applyFilter()
			return nil
		}
		var cmd tea.Cmd
		s.filter, cmd = s.filter.Update(msg)
		s.applyFilter()
		return cmd
	}

	// Awaiting confirmation for a mutating action.
	if s.pendingAction != "" {
		switch msg.String() {
		case "y":
			kind := s.pendingAction
			s.pendingAction = ""
			return s.action(kind)
		default:
			s.pendingAction = ""
			return nil
		}
	}

	switch msg.String() {
	case "up", "k":
		s.list.moveUp()
		return s.ensureConfig()
	case "down", "j":
		s.list.moveDown()
		return s.ensureConfig()
	case "/":
		s.filtering = true
		s.filter.Focus()
		return nil
	case "R":
		return s.load()
	case "a":
		return s.confirm("accept")
	case "r":
		return s.confirm("reject")
	case "d":
		return s.confirm("dismiss")
	case "s":
		dev := s.selected()
		if dev == nil {
			return nil
		}
		return func() tea.Msg {
			return switchToSequentialMsg{deviceID: dev.ID, deviceName: dev.Name()}
		}
	}
	return nil
}

func (s *devicesScreen) selected() *mender.InventoryDevice {
	i := s.list.index()
	if i < 0 || i >= len(s.shown) {
		return nil
	}
	return &s.shown[i]
}

// ensureConfig lazily fetches the configuration of the selected device.
func (s *devicesScreen) ensureConfig() tea.Cmd {
	dev := s.selected()
	if dev == nil {
		return nil
	}
	if _, ok := s.cfgCache[dev.ID]; ok || s.cfgWant == dev.ID {
		return nil
	}
	id := dev.ID
	s.cfgWant = id
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		cfg, _ := s.client.GetDeviceConfiguration(ctx, id) // best-effort
		return deviceConfigMsg{id: id, cfg: cfg}
	}
}

// confirm arms a y/n confirmation prompt for a mutating device action, but only
// when a device is selected.
func (s *devicesScreen) confirm(kind string) tea.Cmd {
	if s.selected() == nil {
		return nil
	}
	s.pendingAction = kind
	return nil
}

func (s *devicesScreen) action(kind string) tea.Cmd {
	dev := s.selected()
	if dev == nil {
		return nil
	}
	id, name := dev.ID, dev.Name()
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		var err error
		switch kind {
		case "accept":
			err = s.client.AcceptDevice(ctx, id)
		case "reject":
			err = s.client.RejectDevice(ctx, id)
		case "dismiss":
			err = s.dismiss(ctx, id)
		}
		return deviceActionMsg{text: fmt.Sprintf("%s %s", kind, name), err: err}
	}
}

// dismiss removes the first auth set of a device.
func (s *devicesScreen) dismiss(ctx context.Context, id string) error {
	dev, err := s.client.GetDevAuthDevice(ctx, id)
	if err != nil {
		return err
	}
	if len(dev.AuthSets) == 0 {
		return fmt.Errorf("device has no auth sets")
	}
	return s.client.SetAuthSetStatus(ctx, id, dev.AuthSets[0].ID, "dismissed")
}

func (s *devicesScreen) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(s.filter.Value()))
	s.shown = s.shown[:0]
	for _, d := range s.all {
		if q == "" || matchDevice(d, q) {
			s.shown = append(s.shown, d)
		}
	}
	sort.SliceStable(s.shown, func(i, j int) bool {
		return s.shown[i].Name() < s.shown[j].Name()
	})
	rows := make([]listRow, len(s.shown))
	for i, d := range s.shown {
		rows[i] = listRow{label: d.Name(), status: d.Status(), meta: d.DeviceType()}
	}
	s.list.setRows(rows)
}

func matchDevice(d mender.InventoryDevice, q string) bool {
	return strings.Contains(strings.ToLower(d.Name()), q) ||
		strings.Contains(strings.ToLower(d.DeviceType()), q) ||
		strings.Contains(strings.ToLower(d.ID), q) ||
		strings.Contains(strings.ToLower(d.Status()), q)
}

func (s *devicesScreen) ListView(w, h int) string {
	headRows := 0
	if s.filtering || s.filter.Value() != "" {
		headRows = 1
	}
	s.list.setHeight(max(1, h-headRows))

	var b strings.Builder
	if headRows == 1 {
		b.WriteString(fitLine(s.filter.View(), w) + "\n")
	}
	if s.loading && len(s.shown) == 0 {
		b.WriteString(muted.Render("loading devices…"))
		return b.String()
	}
	if len(s.shown) == 0 {
		b.WriteString(muted.Render("no devices"))
		return b.String()
	}
	b.WriteString(s.list.render(w))
	return b.String()
}

func (s *devicesScreen) MainView(w, h int) string {
	d := s.selected()
	if d == nil {
		return muted.Render("select a device")
	}
	var b strings.Builder
	if s.pendingAction != "" {
		b.WriteString(errStyle.Render(s.pendingAction+" '"+d.Name()+"'? ") + muted.Render("(y/n)") + "\n\n")
	}
	fmt.Fprintf(&b, "%s  %s\n", bold.Render(d.Name()), statusBadge(d.Status()))
	b.WriteString(muted.Render(d.ID) + "\n\n")
	b.WriteString(kv("device type", text.Render(d.DeviceType()), 13) + "\n\n")

	b.WriteString(section("Inventory") + "\n")
	attrs := append([]mender.InventoryAttr(nil), d.Attributes...)
	sort.Slice(attrs, func(i, j int) bool { return attrs[i].Name < attrs[j].Name })
	shown := 0
	for _, a := range attrs {
		if a.Name == "" {
			continue
		}
		b.WriteString(kv(a.Name, text.Render(fmt.Sprintf("%v", a.Value)), 22) + "\n")
		shown++
	}
	if shown == 0 {
		b.WriteString(muted.Render("  (no attributes)") + "\n")
	}

	if cfg, ok := s.cfgCache[d.ID]; ok {
		b.WriteString("\n" + section("Configuration") + "\n")
		if cfg == nil {
			b.WriteString(muted.Render("  (unavailable)") + "\n")
		} else {
			b.WriteString(muted.Render("  desired") + "\n")
			b.WriteString(renderConfig(cfg.Configured))
			b.WriteString(muted.Render("  reported") + "\n")
			b.WriteString(renderConfig(cfg.Reported))
		}
	} else {
		b.WriteString("\n" + muted.Render("loading configuration…") + "\n")
	}

	return clampHeight(b.String(), h)
}

func renderConfig(m map[string]string) string {
	if len(m) == 0 {
		return muted.Render("    (none)") + "\n"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString("    " + kv(k, text.Render(m[k]), 18) + "\n")
	}
	return b.String()
}
