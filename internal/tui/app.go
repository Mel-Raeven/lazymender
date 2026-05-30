package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mender"
) // screen is implemented by each top-level view. Screens render their content
// into panels owned by the root model; they are handed the exact inner
// dimensions to fill.
type screen interface {
	Init() tea.Cmd
	// Update processes a message and returns a command. Implementations mutate
	// themselves via pointer receivers.
	Update(msg tea.Msg) tea.Cmd
	// Capturing reports whether the screen is consuming raw key input (e.g. a
	// text field is focused), so the root should not treat keys as global nav.
	Capturing() bool
	HelpKeys() string

	// ListTitle / MainTitle label the two panels.
	ListTitle() string
	MainTitle() string
	// ListView renders the left (navigation) panel content to w×h.
	ListView(w, h int) string
	// MainView renders the right (detail) panel content to w×h.
	MainView(w, h int) string
	// FullWidth reports that the screen wants a single full-width panel built
	// from MainTitle/MainView instead of the split layout.
	FullWidth() bool
}

// statusMsg sets a transient status line. Screens emit it via StatusCmd.
type statusMsg struct {
	text  string
	isErr bool
}

// StatusCmd returns a command that sets the global status line.
func StatusCmd(text string, isErr bool) tea.Cmd {
	return func() tea.Msg { return statusMsg{text: text, isErr: isErr} }
}

// switchScreenMsg requests navigation to another screen by index.
type switchScreenMsg struct{ to int }

// switchToSequentialMsg carries a preselected device into the wizard.
type switchToSequentialMsg struct {
	deviceID   string
	deviceName string
}

// SwitchTo returns a command to activate the screen at index i.
func SwitchTo(i int) tea.Cmd { return func() tea.Msg { return switchScreenMsg{to: i} } }

const (
	idxDevices = iota
	idxArtifacts
	idxDeployments
	idxSequential
)

// Model is the root Bubble Tea model.
type Model struct {
	cfg     *config.Config
	client  *mender.Client
	screens []screen
	active  int

	width, height int
	status        string
	statusErr     bool
	showHelp      bool
}

// New constructs the root model and all screens.
func New(cfg *config.Config, client *mender.Client) *Model {
	m := &Model{cfg: cfg, client: client}
	m.screens = []screen{
		newDevicesScreen(client),
		newArtifactsScreen(client),
		newDeploymentsScreen(client),
		newSequentialScreen(client, cfg),
	}
	return m
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.screens))
	for _, s := range m.screens {
		if c := s.Init(); c != nil {
			cmds = append(cmds, c)
		}
	}
	return tea.Batch(cmds...)
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, m.broadcast(msg)

	case statusMsg:
		m.status, m.statusErr = msg.text, msg.isErr
		return m, nil

	case switchScreenMsg:
		return m, m.activate(msg.to)

	case switchToSequentialMsg:
		cmd := m.activate(idxSequential)
		// Forward the preselect message to the now-active sequential screen.
		return m, tea.Batch(cmd, m.screens[idxSequential].Update(msg))

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// Non-key messages are broadcast to all screens so async results land
	// regardless of which screen is currently active.
	return m, m.broadcast(msg)
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.showHelp {
		m.showHelp = false
		return m, nil
	}

	// When the active screen is capturing input, only intercept the hard quit.
	if m.screens[m.active].Capturing() {
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		return m, m.screens[m.active].Update(msg)
	}

	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "tab":
		return m, m.activate((m.active + 1) % len(m.screens))
	case "shift+tab":
		return m, m.activate((m.active - 1 + len(m.screens)) % len(m.screens))
	case "1":
		return m, m.activate(idxDevices)
	case "2":
		return m, m.activate(idxArtifacts)
	case "3":
		return m, m.activate(idxDeployments)
	case "4":
		return m, m.activate(idxSequential)
	}

	return m, m.screens[m.active].Update(msg)
}

func (m *Model) activate(i int) tea.Cmd {
	if i < 0 || i >= len(m.screens) {
		return nil
	}
	m.active = i
	m.status = ""
	return m.screens[i].Init()
}

// broadcast forwards a message to every screen, batching their commands.
func (m *Model) broadcast(msg tea.Msg) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.screens))
	for _, s := range m.screens {
		if c := s.Update(msg); c != nil {
			cmds = append(cmds, c)
		}
	}
	return tea.Batch(cmds...)
}

// View implements tea.Model.
func (m *Model) View() string {
	if m.width == 0 || m.height == 0 {
		return "loading lazymender…"
	}
	if m.showHelp {
		return m.helpView()
	}

	// Responsive chrome: shed the header/status bar first when the terminal
	// gets very short, giving the body as much room as possible.
	showHeader := m.height >= 5
	showStatus := m.height >= 4

	used := 0
	if showHeader {
		used++
	}
	if showStatus {
		used++
	}
	bodyH := m.height - used
	if bodyH < 3 {
		bodyH = 3
	}

	parts := make([]string, 0, 3)
	if showHeader {
		parts = append(parts, m.header())
	}
	parts = append(parts, m.body(bodyH))
	if showStatus {
		parts = append(parts, m.statusBar())
	}
	return strings.Join(parts, "\n")
}

// minSplitWidth is the narrowest terminal that still shows both panels
// side-by-side. Below it, the detail panel is dropped and the list takes over.
const minSplitWidth = 62

func (m *Model) body(bodyH int) string {
	s := m.screens[m.active]
	if s.FullWidth() {
		content := s.MainView(m.width-2, bodyH-2)
		return panel(s.MainTitle(), content, m.width, bodyH, true)
	}

	// Narrow: collapse to a single full-width list panel (navigation wins;
	// the detail panel is hidden until there's room for it).
	if m.width < minSplitWidth {
		content := s.ListView(m.width-2, bodyH-2)
		return panel(s.ListTitle(), content, m.width, bodyH, true)
	}

	leftW := m.width * 34 / 100
	leftW = clamp(leftW, 28, 46)
	if leftW > m.width-24 {
		leftW = m.width - 24
	}
	if leftW < 12 {
		leftW = 12
	}
	mainW := m.width - leftW

	listContent := s.ListView(leftW-2, bodyH-2)
	mainContent := s.MainView(mainW-2, bodyH-2)

	left := panel(s.ListTitle(), listContent, leftW, bodyH, true)
	right := panel(s.MainTitle(), mainContent, mainW, bodyH, false)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func (m *Model) header() string {
	titles := []string{"Devices", "Artifacts", "Deployments", "Sequential"}

	build := func(shortTabs, withBrand, withServer bool) string {
		tabs := make([]string, len(titles))
		for i, t := range titles {
			label := " " + itoa(i+1) + " "
			if !shortTabs {
				label += t + " "
			}
			if i == m.active {
				tabs[i] = tabActiveStyle.Render(label)
			} else {
				tabs[i] = tabInactiveStyle.Render(label)
			}
		}
		left := strings.Join(tabs, muted.Render("│"))
		if withBrand {
			left = brandStyle.Render("lazymender") + " " + left
		}
		if withServer {
			server := muted.Render(m.client.BaseURL())
			gap := m.width - lipgloss.Width(left) - lipgloss.Width(server)
			if gap < 1 {
				gap = 1
			}
			left += strings.Repeat(" ", gap) + server
		}
		return left
	}

	// Try richest first, drop elements until it fits: server → names → brand.
	for _, o := range []struct{ shortTabs, brand, server bool }{
		{false, true, true},
		{false, true, false},
		{true, true, false},
		{true, false, false},
	} {
		if s := build(o.shortTabs, o.brand, o.server); lipgloss.Width(s) <= m.width {
			return s
		}
	}
	return truncate(build(true, false, false), m.width)
}

func (m *Model) statusBar() string {
	help := statusBarStyle.Render(m.screens[m.active].HelpKeys())
	hint := muted.Render("?·help  q·quit")

	status := ""
	if m.status != "" {
		if m.statusErr {
			status = errStyle.Render("✗ " + m.status)
		} else {
			status = okStyle.Render("✓ " + m.status)
		}
	}

	leftPart := help
	if status != "" {
		leftPart = status + muted.Render("  ·  ") + help
	}

	// Full: help/status on the left, key hint right-aligned.
	if gap := m.width - lipgloss.Width(leftPart) - lipgloss.Width(hint); gap >= 1 {
		return leftPart + strings.Repeat(" ", gap) + hint
	}
	// Drop the hint if the left side still fits.
	if lipgloss.Width(leftPart) <= m.width {
		return leftPart
	}
	// Too cramped: prefer showing the transient status over the help keys.
	if status != "" {
		return truncate(status, m.width)
	}
	return truncate(help, m.width)
}

func (m *Model) helpView() string {
	help := bold.Render("lazymender — keybindings") + "\n\n" +
		section("Global") + "\n" +
		"  tab / shift+tab    cycle screens\n" +
		"  1 2 3 4            jump to Devices / Artifacts / Deployments / Sequential\n" +
		"  ?                  toggle this help\n" +
		"  q / ctrl+c         quit\n\n" +
		section("Devices") + "\n" +
		"  ↑/↓ or j/k  move      a accept   r reject   d dismiss  (y/n to confirm)\n" +
		"  s  start sequential deploy for selected device\n" +
		"  / filter            R refresh\n\n" +
		section("Artifacts") + "\n" +
		"  u upload .mender    x delete    R refresh\n\n" +
		section("Deployments") + "\n" +
		"  n new deployment    b abort     R refresh   (detail updates live)\n" +
		"  in the form: ←/→ pick artifact · target all/specific · space select devices\n\n" +
		section("Sequential") + "\n" +
		"  tab switch device/profile pane   ↑/↓ select   enter start   R refresh\n" +
		"  n new profile   e edit profile   x delete profile\n" +
		"  in the form: ←/→ pick artifact · ctrl+a add config · ctrl+d remove config\n" +
		"  pick a device + profile and run the config → deploy workflow\n\n" +
		muted.Render("press any key to close")
	return helpBoxStyle.Render(help)
}
