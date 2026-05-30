package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/scarydemon/lazymender/internal/config"
)

// profileForm creates or edits a provisioning profile: a name, an artifact
// chosen from the available releases, and zero or more config key/value pairs.
//
// Field layout (by focus index): 0 = name, 1 = artifact selector, then each
// config pair occupies two indices (key, value) starting at index 2.
type profileForm struct {
	editing  bool
	editIdx  int
	origName string

	name  textinput.Model
	pairs []configPair
	focus int

	artifacts []string // release names to pick from
	artIdx    int      // selected index, -1 when none available

	err string
}

type configPair struct {
	key textinput.Model
	val textinput.Model
}

func newField(placeholder string) textinput.Model {
	t := textinput.New()
	t.Placeholder = placeholder
	t.Prompt = ""
	t.CharLimit = 128
	t.Width = 32
	t.PlaceholderStyle = muted
	t.TextStyle = text
	return t
}

func newConfigPair() configPair {
	return configPair{
		key: newField("key"),
		val: newField("value"),
	}
}

// newProfileForm builds a blank create form, picking from the given artifacts.
func newProfileForm(artifacts []string) *profileForm {
	f := &profileForm{
		name:      newField("e.g. robot-bootstrap"),
		pairs:     []configPair{newConfigPair()},
		artifacts: artifacts,
		artIdx:    -1,
	}
	if len(artifacts) > 0 {
		f.artIdx = 0
	}
	f.setFocus(0)
	return f
}

// editProfileForm builds a form prefilled from an existing profile.
func editProfileForm(idx int, p config.Profile, artifacts []string) *profileForm {
	// Ensure the profile's current artifact is selectable even if it is no
	// longer present in the fetched release list.
	arts := append([]string(nil), artifacts...)
	if p.ArtifactName != "" && indexOf(arts, p.ArtifactName) < 0 {
		arts = append(arts, p.ArtifactName)
	}

	f := &profileForm{
		editing:   true,
		editIdx:   idx,
		origName:  p.Name,
		name:      newField("name"),
		artifacts: arts,
		artIdx:    indexOf(arts, p.ArtifactName),
	}
	f.name.SetValue(p.Name)

	for _, k := range sortedKeys(p.Config) {
		cp := newConfigPair()
		cp.key.SetValue(k)
		cp.val.SetValue(p.Config[k])
		f.pairs = append(f.pairs, cp)
	}
	if len(f.pairs) == 0 {
		f.pairs = []configPair{newConfigPair()}
	}
	if f.artIdx < 0 && len(arts) > 0 {
		f.artIdx = 0
	}
	f.setFocus(0)
	return f
}

// setArtifacts refreshes the pickable list, keeping the current selection by
// name where possible.
func (f *profileForm) setArtifacts(artifacts []string) {
	current := f.artifactName()
	f.artifacts = append([]string(nil), artifacts...)
	if current != "" && indexOf(f.artifacts, current) < 0 {
		f.artifacts = append(f.artifacts, current)
	}
	f.artIdx = indexOf(f.artifacts, current)
	if f.artIdx < 0 && len(f.artifacts) > 0 {
		f.artIdx = 0
	}
}

func (f *profileForm) title() string {
	if f.editing {
		return "Edit Profile"
	}
	return "New Profile"
}

func (f *profileForm) fieldCount() int { return 2 + 2*len(f.pairs) }

// inputAt returns the text input at focus index i, or nil for the artifact
// selector (index 1), which is not a text field.
func (f *profileForm) inputAt(i int) *textinput.Model {
	switch {
	case i == 0:
		return &f.name
	case i == 1:
		return nil
	default:
		j := i - 2
		pair := j / 2
		if pair >= len(f.pairs) {
			return nil
		}
		if j%2 == 0 {
			return &f.pairs[pair].key
		}
		return &f.pairs[pair].val
	}
}

func (f *profileForm) setFocus(i int) tea.Cmd {
	n := f.fieldCount()
	if i < 0 {
		i = 0
	}
	if i >= n {
		i = n - 1
	}
	for k := 0; k < n; k++ {
		if in := f.inputAt(k); in != nil {
			in.Blur()
		}
	}
	f.focus = i
	if in := f.inputAt(i); in != nil {
		return in.Focus()
	}
	return nil
}

func (f *profileForm) cycleArtifact(delta int) {
	if len(f.artifacts) == 0 {
		return
	}
	f.artIdx = (f.artIdx + delta + len(f.artifacts)) % len(f.artifacts)
}

func (f *profileForm) artifactName() string {
	if f.artIdx >= 0 && f.artIdx < len(f.artifacts) {
		return f.artifacts[f.artIdx]
	}
	return ""
}

func (f *profileForm) addPair() tea.Cmd {
	f.pairs = append(f.pairs, newConfigPair())
	return f.setFocus(2 + 2*(len(f.pairs)-1))
}

// removePair drops the config row the cursor is on.
func (f *profileForm) removePair() tea.Cmd {
	if f.focus < 2 {
		return nil
	}
	pair := (f.focus - 2) / 2
	if pair >= len(f.pairs) {
		return nil
	}
	f.pairs = append(f.pairs[:pair], f.pairs[pair+1:]...)
	if len(f.pairs) == 0 {
		f.pairs = []configPair{newConfigPair()}
	}
	return f.setFocus(min(f.focus, f.fieldCount()-1))
}

// update routes a message to the form. Navigation and structural keys are
// handled here; other keys go to the focused input (the artifact selector has
// no input, so ←/→ cycle it instead).
func (f *profileForm) update(msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "tab", "down":
			return f.setFocus(f.focus + 1)
		case "shift+tab", "up":
			return f.setFocus(f.focus - 1)
		case "ctrl+a":
			return f.addPair()
		case "ctrl+d":
			return f.removePair()
		case "left":
			if f.focus == 1 {
				f.cycleArtifact(-1)
				return nil
			}
		case "right":
			if f.focus == 1 {
				f.cycleArtifact(1)
				return nil
			}
		}
	}
	if in := f.inputAt(f.focus); in != nil {
		var cmd tea.Cmd
		*in, cmd = in.Update(msg)
		return cmd
	}
	return nil
}

// build assembles a config.Profile from the current field values. Required-field
// and uniqueness validation is left to config.AddProfile / UpdateProfile.
func (f *profileForm) build() config.Profile {
	cfgMap := map[string]string{}
	for _, p := range f.pairs {
		k := strings.TrimSpace(p.key.Value())
		if k == "" {
			continue
		}
		cfgMap[k] = strings.TrimSpace(p.val.Value())
	}
	return config.Profile{
		Name:         strings.TrimSpace(f.name.Value()),
		ArtifactName: f.artifactName(),
		Config:       cfgMap,
	}
}

func (f *profileForm) view(w int) string {
	var b strings.Builder
	b.WriteString(section(f.title()) + "\n")
	b.WriteString(muted.Render("Edit the fields, then press enter to save.") + "\n\n")

	b.WriteString(f.fieldLine("name", f.name, 0))
	b.WriteString(f.artifactLine())

	b.WriteString("\n" + section("Config") + "  " +
		muted.Render("(device configuration applied before deploy)") + "\n")
	for i := range f.pairs {
		keyIdx := 2 + 2*i
		row := f.fieldCell(f.pairs[i].key, keyIdx) +
			muted.Render("  =  ") +
			f.fieldCell(f.pairs[i].val, keyIdx+1)
		b.WriteString(row + "\n")
	}

	b.WriteString("\n")
	if f.err != "" {
		b.WriteString(errStyle.Render("✗ "+f.err) + "\n")
	}
	b.WriteString(muted.Render("tab/↑↓ move · ←/→ pick artifact · ctrl+a add · ctrl+d remove · enter save · esc cancel"))
	return b.String()
}

// fieldLine renders a labelled, full-width input row.
func (f *profileForm) fieldLine(label string, in textinput.Model, idx int) string {
	marker := "  "
	lbl := muted.Render(fitLine(label, 9))
	if idx == f.focus {
		marker = accent.Render("▌ ")
		lbl = accent.Render(fitLine(label, 9))
	}
	return marker + lbl + " " + in.View() + "\n"
}

// artifactLine renders the artifact selector (index 1).
func (f *profileForm) artifactLine() string {
	marker := "  "
	lbl := muted.Render(fitLine("artifact", 9))
	focused := f.focus == 1
	if focused {
		marker = accent.Render("▌ ")
		lbl = accent.Render(fitLine("artifact", 9))
	}

	var val string
	switch {
	case len(f.artifacts) == 0:
		val = warnStyle.Render("no artifacts available — upload one first")
	default:
		name := f.artifactName()
		counter := muted.Render(fmt.Sprintf("  (%d/%d)", f.artIdx+1, len(f.artifacts)))
		if focused {
			val = accent.Render("‹ ") + bold.Render(name) + accent.Render(" ›") + counter
		} else {
			val = muted.Render("‹ ") + text.Render(name) + muted.Render(" ›") + counter
		}
	}
	return marker + lbl + " " + val + "\n"
}

// fieldCell renders a single inline input (used for the key = value rows).
func (f *profileForm) fieldCell(in textinput.Model, idx int) string {
	style := lipgloss.NewStyle().Foreground(colorBorder)
	if idx == f.focus {
		style = lipgloss.NewStyle().Foreground(colorAccent)
	}
	return style.Render("[") + in.View() + style.Render("]")
}

// indexOf returns the index of s in xs, or -1.
func indexOf(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return -1
}

// sortedKeys returns the keys of m in sorted order for stable rendering.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
