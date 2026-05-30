package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/scarydemon/lazymender/internal/mender"
)

type artifactsScreen struct {
	client *mender.Client

	list      itemList
	artifacts []mender.Artifact
	loading   bool

	pathInput textinput.Model
	entering  bool
	spin      spinner.Model
	uploading bool

	confirmDelete bool
}

type artifactsLoadedMsg struct {
	artifacts []mender.Artifact
	err       error
}

type uploadDoneMsg struct {
	name string
	err  error
}

type artifactDeletedMsg struct {
	name string
	err  error
}

func newArtifactsScreen(client *mender.Client) *artifactsScreen {
	pi := textinput.New()
	pi.Placeholder = "/path/to/artifact.mender"
	pi.Prompt = "upload: "

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	s := &artifactsScreen{client: client, pathInput: pi, spin: sp, loading: true}
	s.list.active = true
	return s
}

func (s *artifactsScreen) ListTitle() string {
	return fmt.Sprintf("Artifacts (%d)", len(s.artifacts))
}

func (s *artifactsScreen) MainTitle() string { return "Details" }

func (s *artifactsScreen) FullWidth() bool { return false }

func (s *artifactsScreen) HelpKeys() string {
	if s.entering {
		return "enter upload · esc cancel"
	}
	if s.confirmDelete {
		return "y confirm delete · n cancel"
	}
	return "↑/↓ move · u upload · x delete · R refresh"
}

func (s *artifactsScreen) Capturing() bool { return s.entering }

func (s *artifactsScreen) Init() tea.Cmd { return s.load() }

func (s *artifactsScreen) load() tea.Cmd {
	s.loading = true
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		arts, err := s.client.ListArtifacts(ctx, 1, 200)
		return artifactsLoadedMsg{artifacts: arts, err: err}
	}
}

func (s *artifactsScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case artifactsLoadedMsg:
		s.loading = false
		if msg.err != nil {
			return StatusCmd("load artifacts: "+errText(msg.err), true)
		}
		s.artifacts = msg.artifacts
		s.rebuild()
		return nil

	case uploadDoneMsg:
		s.uploading = false
		if msg.err != nil {
			return StatusCmd("upload "+msg.name+": "+errText(msg.err), true)
		}
		return tea.Batch(s.load(), StatusCmd("uploaded "+msg.name, false))

	case artifactDeletedMsg:
		if msg.err != nil {
			return StatusCmd("delete "+msg.name+": "+errText(msg.err), true)
		}
		return tea.Batch(s.load(), StatusCmd("deleted "+msg.name, false))

	case spinner.TickMsg:
		if s.uploading {
			var cmd tea.Cmd
			s.spin, cmd = s.spin.Update(msg)
			return cmd
		}
		return nil

	case tea.KeyMsg:
		return s.handleKey(msg)
	}
	return nil
}

func (s *artifactsScreen) handleKey(msg tea.KeyMsg) tea.Cmd {
	if s.entering {
		switch msg.String() {
		case "esc":
			s.entering = false
			s.pathInput.Blur()
			s.pathInput.SetValue("")
			return nil
		case "enter":
			path := strings.TrimSpace(s.pathInput.Value())
			s.entering = false
			s.pathInput.Blur()
			s.pathInput.SetValue("")
			if path == "" {
				return nil
			}
			return s.upload(path)
		}
		var cmd tea.Cmd
		s.pathInput, cmd = s.pathInput.Update(msg)
		return cmd
	}

	if s.confirmDelete {
		switch msg.String() {
		case "y":
			s.confirmDelete = false
			return s.delete()
		default:
			s.confirmDelete = false
			return nil
		}
	}

	switch msg.String() {
	case "up", "k":
		s.list.moveUp()
		return nil
	case "down", "j":
		s.list.moveDown()
		return nil
	case "u":
		s.entering = true
		s.pathInput.Focus()
		return nil
	case "x":
		if s.selected() != nil {
			s.confirmDelete = true
		}
		return nil
	case "R":
		return s.load()
	}
	return nil
}

func (s *artifactsScreen) selected() *mender.Artifact {
	i := s.list.index()
	if i < 0 || i >= len(s.artifacts) {
		return nil
	}
	return &s.artifacts[i]
}

func (s *artifactsScreen) upload(path string) tea.Cmd {
	if _, err := os.Stat(path); err != nil {
		return StatusCmd("upload: "+err.Error(), true)
	}
	s.uploading = true
	name := filepath.Base(path)
	uploadCmd := func() tea.Msg {
		// Uploads can take a while; use a generous independent context.
		ctx, cancel := uploadCtx()
		defer cancel()
		err := s.client.UploadArtifact(ctx, path, "", nil)
		return uploadDoneMsg{name: name, err: err}
	}
	return tea.Batch(uploadCmd, s.spin.Tick)
}

func (s *artifactsScreen) delete() tea.Cmd {
	art := s.selected()
	if art == nil {
		return nil
	}
	id, name := art.ID, art.Name
	return func() tea.Msg {
		ctx, cancel := apiCtx()
		defer cancel()
		err := s.client.DeleteArtifact(ctx, id)
		return artifactDeletedMsg{name: name, err: err}
	}
}

func (s *artifactsScreen) rebuild() {
	rows := make([]listRow, len(s.artifacts))
	for i, a := range s.artifacts {
		rows[i] = listRow{label: a.Name, meta: humanSize(a.Size)}
	}
	s.list.setRows(rows)
}

func (s *artifactsScreen) ListView(w, h int) string {
	s.list.setHeight(h)
	if s.loading && len(s.artifacts) == 0 {
		return muted.Render("loading artifacts…")
	}
	if len(s.artifacts) == 0 {
		return muted.Render("no artifacts —\npress u to upload\na .mender file")
	}
	return s.list.render(w)
}

func (s *artifactsScreen) MainView(w, h int) string {
	var b strings.Builder

	if s.entering {
		b.WriteString(section("Upload artifact") + "\n")
		b.WriteString(fitLine(s.pathInput.View(), w) + "\n\n")
	}
	if s.uploading {
		b.WriteString(warnStyle.Render(s.spin.View()+" uploading…") + "\n\n")
	}

	art := s.selected()
	if art == nil {
		if b.Len() == 0 {
			return muted.Render("select an artifact")
		}
		return clampHeight(b.String(), h)
	}

	if s.confirmDelete {
		b.WriteString(errStyle.Render("delete '"+art.Name+"'? ") + muted.Render("(y/n)") + "\n\n")
	}

	b.WriteString(bold.Render(art.Name) + "\n\n")
	signed := "no"
	if art.Signed {
		signed = "yes"
	}
	b.WriteString(kv("size", text.Render(humanSize(art.Size)), 14) + "\n")
	b.WriteString(kv("signed", text.Render(signed), 14) + "\n")
	b.WriteString(kv("modified", text.Render(art.Modified.Format("2006-01-02 15:04")), 14) + "\n")
	if art.Description != "" {
		b.WriteString(kv("description", text.Render(art.Description), 14) + "\n")
	}
	b.WriteString("\n" + section("Compatible device types") + "\n")
	if len(art.DeviceTypesCompatible) == 0 {
		b.WriteString(muted.Render("  (none listed)") + "\n")
	}
	for _, dt := range art.DeviceTypesCompatible {
		b.WriteString("  " + accent.Render("•") + " " + text.Render(dt) + "\n")
	}

	return clampHeight(b.String(), h)
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
