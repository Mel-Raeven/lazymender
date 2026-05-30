package tui

import (
	"fmt"
	"strings"

	"github.com/scarydemon/lazymender/internal/mender"
)

// deployTarget selects who a new deployment goes to.
type deployTarget int

const (
	targetAll      deployTarget = iota // all accepted devices
	targetSpecific                     // a hand-picked subset
)

// deployForm drives the "new deployment" workflow: pick an artifact/release and
// choose whether to deploy to every accepted device or a specific selection.
//
// Focus indices: 0 = artifact selector, 1 = target toggle, 2 = device list
// (only present when target == targetSpecific).
type deployForm struct {
	artifacts  []string
	artIdx     int
	artLoading bool

	devices    []mender.InventoryDevice
	devLoading bool
	chosen     map[string]bool
	devList    itemList

	target deployTarget
	focus  int

	err string
}

func newDeployForm() *deployForm {
	return &deployForm{
		artIdx:     -1,
		artLoading: true,
		devLoading: true,
		chosen:     map[string]bool{},
		target:     targetAll,
	}
}

func (f *deployForm) fieldCount() int {
	if f.target == targetSpecific {
		return 3
	}
	return 2
}

// setArtifacts refreshes the pickable releases, keeping the selection by name.
func (f *deployForm) setArtifacts(names []string) {
	current := f.artifactName()
	f.artifacts = append([]string(nil), names...)
	f.artLoading = false
	f.artIdx = indexOf(f.artifacts, current)
	if f.artIdx < 0 && len(f.artifacts) > 0 {
		f.artIdx = 0
	}
}

func (f *deployForm) setDevices(devs []mender.InventoryDevice) {
	f.devices = devs
	f.devLoading = false
	f.rebuildDevRows()
}

func (f *deployForm) rebuildDevRows() {
	rows := make([]listRow, len(f.devices))
	for i, d := range f.devices {
		box := "[ ]"
		if f.chosen[d.ID] {
			box = "[x]"
		}
		rows[i] = listRow{label: box + " " + d.Name(), meta: d.DeviceType()}
	}
	f.devList.setRows(rows)
}

func (f *deployForm) artifactName() string {
	if f.artIdx >= 0 && f.artIdx < len(f.artifacts) {
		return f.artifacts[f.artIdx]
	}
	return ""
}

func (f *deployForm) cycleArtifact(delta int) {
	if len(f.artifacts) == 0 {
		return
	}
	f.artIdx = (f.artIdx + delta + len(f.artifacts)) % len(f.artifacts)
}

func (f *deployForm) toggleTarget() {
	if f.target == targetAll {
		f.target = targetSpecific
	} else {
		f.target = targetAll
		if f.focus > 1 {
			f.focus = 1
		}
	}
}

func (f *deployForm) chosenCount() int {
	n := 0
	for _, d := range f.devices {
		if f.chosen[d.ID] {
			n++
		}
	}
	return n
}

// toggleAll selects every device, or clears the selection if all are selected.
func (f *deployForm) toggleAll() {
	selectAll := f.chosenCount() != len(f.devices)
	for _, d := range f.devices {
		f.chosen[d.ID] = selectAll
	}
	f.rebuildDevRows()
}

func (f *deployForm) nextField() { f.focus = (f.focus + 1) % f.fieldCount() }
func (f *deployForm) prevField() { f.focus = (f.focus - 1 + f.fieldCount()) % f.fieldCount() }

// update handles a key while the form is open. Returns true when the key was
// consumed (so the caller knows not to treat it as something else).
func (f *deployForm) update(key string) {
	switch key {
	case "tab":
		f.nextField()
	case "shift+tab":
		f.prevField()
	case "up", "k":
		if f.focus == 2 {
			f.devList.moveUp()
		} else {
			f.prevField()
		}
	case "down", "j":
		if f.focus == 2 {
			f.devList.moveDown()
		} else {
			f.nextField()
		}
	case "left", "h":
		switch f.focus {
		case 0:
			f.cycleArtifact(-1)
		case 1:
			f.toggleTarget()
		}
	case "right", "l":
		switch f.focus {
		case 0:
			f.cycleArtifact(1)
		case 1:
			f.toggleTarget()
		}
	case " ", "x":
		switch f.focus {
		case 1:
			f.toggleTarget()
		case 2:
			if d := f.currentDevice(); d != nil {
				f.chosen[d.ID] = !f.chosen[d.ID]
				f.rebuildDevRows()
			}
		}
	case "ctrl+a":
		if f.focus == 2 {
			f.toggleAll()
		}
	}
}

func (f *deployForm) currentDevice() *mender.InventoryDevice {
	i := f.devList.index()
	if i < 0 || i >= len(f.devices) {
		return nil
	}
	return &f.devices[i]
}

// validate returns the artifact name and target device IDs, or an error. A nil
// id slice with a nil error means "all accepted devices".
func (f *deployForm) validate() (name string, ids []string, err error) {
	name = f.artifactName()
	if name == "" {
		return "", nil, fmt.Errorf("select an artifact to deploy")
	}
	if f.target == targetAll {
		return name, nil, nil
	}
	for _, d := range f.devices {
		if f.chosen[d.ID] {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		return "", nil, fmt.Errorf("select at least one device (space to toggle)")
	}
	return name, ids, nil
}

func (f *deployForm) view(w, h int) string {
	var b strings.Builder
	b.WriteString(section("New deployment") + "\n\n")

	// Artifact selector.
	b.WriteString(f.selectorLine("artifact", 0))

	// Target toggle.
	b.WriteString(f.targetLine(1))

	if f.target == targetSpecific {
		b.WriteString("\n" + section(fmt.Sprintf("Devices (%d selected)", f.chosenCount())))
		if f.focus == 2 {
			b.WriteString(" " + accent.Render("◀"))
		}
		b.WriteString("\n")
		b.WriteString(f.deviceListView(w, h))
	}

	b.WriteString("\n")
	if f.err != "" {
		b.WriteString(errStyle.Render("✗ "+f.err) + "\n")
	}
	b.WriteString(muted.Render("tab move · ←/→ pick · space toggle · ctrl+a all · enter create · esc cancel"))
	return clampHeight(b.String(), h)
}

func (f *deployForm) selectorLine(label string, idx int) string {
	marker, lbl := "  ", muted.Render(fitLine(label, 9))
	focused := f.focus == idx
	if focused {
		marker, lbl = accent.Render("▌ "), accent.Render(fitLine(label, 9))
	}

	var val string
	switch {
	case f.artLoading && len(f.artifacts) == 0:
		val = muted.Render("loading artifacts…")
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

func (f *deployForm) targetLine(idx int) string {
	marker, lbl := "  ", muted.Render(fitLine("target", 9))
	if f.focus == idx {
		marker, lbl = accent.Render("▌ "), accent.Render(fitLine("target", 9))
	}
	radio := func(on bool, text string) string {
		dot := "( )"
		if on {
			dot = accent.Render("(•)")
		}
		if on {
			return dot + " " + bold.Render(text)
		}
		return dot + " " + muted.Render(text)
	}
	val := radio(f.target == targetAll, "all accepted") + "   " +
		radio(f.target == targetSpecific, "specific devices")
	return marker + lbl + " " + val + "\n"
}

func (f *deployForm) deviceListView(w, h int) string {
	if f.devLoading && len(f.devices) == 0 {
		return muted.Render("  loading devices…")
	}
	if len(f.devices) == 0 {
		return warnStyle.Render("  no accepted devices")
	}
	// Leave room for the header lines and footer hint above/below.
	rows := h - 8
	if rows < 3 {
		rows = 3
	}
	f.devList.active = f.focus == 2
	f.devList.setHeight(rows)
	return f.devList.render(w)
}
