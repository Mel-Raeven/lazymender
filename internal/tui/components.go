package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// itoa is a tiny strconv.Itoa alias for terse call sites.
func itoa(i int) string { return strconv.Itoa(i) }

// clamp constrains v to the inclusive range [lo, hi].
func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// clampHeight returns at most h lines of s.
func clampHeight(s string, h int) string {
	if h < 1 {
		h = 1
	}
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

// fitLine truncates s to width w (ANSI-aware) and right-pads with spaces so the
// returned string occupies exactly w display columns.
func fitLine(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = strings.ReplaceAll(s, "\t", "    ")
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	gap := w - ansi.StringWidth(s)
	if gap > 0 {
		s += strings.Repeat(" ", gap)
	}
	return s
}

// truncate shortens s to at most w columns, adding an ellipsis if cut.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// panel renders content inside a rounded border with the title embedded in the
// top edge. The whole block is exactly w columns wide and h rows tall.
// When active, the border and title use the accent color.
func panel(title, content string, w, h int, active bool) string {
	if w < 4 {
		w = 4
	}
	if h < 3 {
		h = 3
	}
	bc := colorBorder
	tc := colorMuted
	if active {
		bc = colorAccent
		tc = colorAccent
	}
	bs := lipgloss.NewStyle().Foreground(bc)
	ts := lipgloss.NewStyle().Foreground(tc).Bold(true)

	inner := w - 2 // columns between the corner glyphs
	lines := make([]string, 0, h)
	lines = append(lines, topBorder(title, inner, bs, ts))

	body := strings.Split(content, "\n")
	bodyH := h - 2
	for i := 0; i < bodyH; i++ {
		var line string
		if i < len(body) {
			line = body[i]
		}
		lines = append(lines, bs.Render("│")+fitLine(line, inner)+bs.Render("│"))
	}
	lines = append(lines, bs.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(lines, "\n")
}

// topBorder builds "╭─ Title ──────╮" sized to inner columns.
func topBorder(title string, inner int, bs, ts lipgloss.Style) string {
	if title == "" {
		return bs.Render("╭" + strings.Repeat("─", inner) + "╮")
	}
	const lead = "─ "
	styled := ts.Render(title)
	consumed := ansi.StringWidth(lead) + ansi.StringWidth(title) + 1 // +1 trailing space
	if consumed > inner {
		// Title too long: truncate it to fit, drop trailing fill.
		avail := inner - ansi.StringWidth(lead) - 1
		styled = ts.Render(truncate(title, max(0, avail)))
		consumed = ansi.StringWidth(lead) + ansi.StringWidth(stripANSI(styled)) + 1
	}
	fill := inner - consumed
	if fill < 0 {
		fill = 0
	}
	return bs.Render("╭"+lead) + styled + bs.Render(" "+strings.Repeat("─", fill)+"╮")
}

func stripANSI(s string) string { return ansi.Strip(s) }

// section renders a bold accent header followed by a newline.
func section(label string) string { return sectionStyle.Render(label) }

// kv renders an aligned "key   value" line. keyW is the key column width.
func kv(key, value string, keyW int) string {
	return muted.Render(fitLine(key, keyW)) + " " + value
}

// itemList is a compact, scrollable single-column list used in the left panel.
// Each row is a short label preceded by an optional status dot, with a left
// accent bar marking the cursor.
type itemList struct {
	rows   []listRow
	cursor int
	offset int
	height int // visible rows
	active bool
}

type listRow struct {
	label  string // primary text
	status string // optional status for the leading dot
	meta   string // optional dim suffix (right-aligned-ish)
}

func (l *itemList) setRows(rows []listRow) {
	l.rows = rows
	if l.cursor >= len(rows) {
		l.cursor = max(0, len(rows)-1)
	}
	l.clampOffset()
}

func (l *itemList) setHeight(h int) {
	if h < 1 {
		h = 1
	}
	l.height = h
	l.clampOffset()
}

func (l *itemList) moveUp() {
	if l.cursor > 0 {
		l.cursor--
		l.clampOffset()
	}
}

func (l *itemList) moveDown() {
	if l.cursor < len(l.rows)-1 {
		l.cursor++
		l.clampOffset()
	}
}

func (l *itemList) clampOffset() {
	if l.height < 1 {
		l.height = 1
	}
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+l.height {
		l.offset = l.cursor - l.height + 1
	}
	if l.offset < 0 {
		l.offset = 0
	}
}

func (l *itemList) index() int { return l.cursor }

// render returns exactly l.height lines, each fit to width w.
func (l *itemList) render(w int) string {
	out := make([]string, 0, l.height)
	for i := 0; i < l.height; i++ {
		idx := l.offset + i
		if idx >= len(l.rows) {
			out = append(out, "")
			continue
		}
		out = append(out, l.renderRow(l.rows[idx], idx == l.cursor, w))
	}
	return strings.Join(out, "\n")
}

func (l *itemList) renderRow(r listRow, selected bool, w int) string {
	bar := " "
	if selected {
		if l.active {
			bar = accent.Render("▌")
		} else {
			bar = muted.Render("▌")
		}
	}
	dot := " "
	if r.status != "" {
		dot = statusDot(r.status)
	}
	label := r.label
	if selected {
		if l.active {
			label = lipgloss.NewStyle().Bold(true).Foreground(colorText).Render(label)
		} else {
			label = bold.Render(label)
		}
	} else {
		label = text.Render(label)
	}

	// bar + space + dot + space + label  → leading fixed cost = 4 columns
	const lead = 4
	avail := w - lead
	if avail < 1 {
		avail = 1
	}
	meta := ""
	if r.meta != "" {
		// Reserve room for the meta on the right if it fits.
		mw := ansi.StringWidth(r.meta)
		if mw+2 < avail {
			labelCol := avail - mw - 1
			label = fitLine(label, labelCol)
			meta = muted.Render(r.meta)
		}
	}
	line := bar + " " + dot + " " + label
	if meta != "" {
		line += " " + meta
	}
	return fitLine(line, w)
}
