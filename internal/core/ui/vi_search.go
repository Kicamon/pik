package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"pi-goui/internal/core/render"
)

func (m *Model) searchPrompt() string {
	query := strings.ReplaceAll(m.search, "\n", "↵")
	if m.searching == "find" {
		return " 查找：" + query + "▏  · Enter 下一项 / Esc 关闭"
	}
	return " " + m.searching + query + "▏"
}

// Vi search commits on Enter. Until then neither the cursor nor the previous
// query changes, so Esc cancels without having to reconstruct an old viewport.
func (m *Model) viSearchKey(t *tab, k tea.KeyPressMsg, chord string) tea.Cmd {
	switch {
	case chord == "escape" || m.cfg.Keys.Match("tui.altScreen.searchClose", chord):
		m.searching = ""
	case chord == "enter" || m.cfg.Keys.Match("tui.input.submit", chord):
		backward := m.searching == "?"
		m.searching = ""
		if len(t.dialogs) > 0 && t.dialogs[0].preview != nil {
			d := t.dialogs[0]
			p := m.previewPane(d, m.popupGeometry(d))
			p.cursor.vi.SetSearch(m.search, backward)
			return m.readingKey(t, p, "n", "n")
		}
		if m.inspectorFullscreen() {
			p := m.readingPane(t)
			p.cursor.vi.SetSearch(m.search, backward)
			return m.readingKey(t, p, "n", "n")
		}
		switch t.pane {
		case draftPane:
			t.editor.Vi.SetSearch(m.search, backward)
			t.editor.ViKey("n")
			m.resizeEditor(t)
		case chatPane, detailPane:
			p := m.readingPane(t)
			p.cursor.vi.SetSearch(m.search, backward)
			return m.readingKey(t, p, "n", "n")
		case sidePane:
			if m.search != "" {
				t.tree.query = m.search
			}
			t.tree.backward = backward
			t.tree.find(false)
			t.tree.reveal(m.height)
		}
	case m.cfg.Keys.Match("tui.editor.deleteCharBackward", chord):
		g := uniseg.NewGraphemes(m.search)
		start := 0
		for g.Next() {
			start, _ = g.Positions()
		}
		m.search = m.search[:start]
	default:
		m.search += render.Clean(viTextKey(k))
	}
	return nil
}

func (m *Model) previewPane(d *dialog, layout popupLayout) readingPane {
	p := d.preview
	return readingPane{p.rows, &p.cursor, &p.selection, &d.selected, max(1, layout.count)}
}

func (p *treePreview) wrap(width int) {
	p.width = width
	p.lines = nil
	var spans []render.ContentSpan
	for _, line := range strings.Split(p.text, "\n") {
		for i, part := range strings.Split(ansi.Hardwrap(line, max(1, width), true), "\n") {
			p.lines = append(p.lines, part)
			spans = append(spans, render.ContentSpan{Content: true, End: ansi.StringWidth(part), Soft: i != 0})
		}
	}
	p.rows = render.RowsWithSpans(p.lines, spans)
	p.selection = transcriptSelection{}
	p.cursor.placed = true
}

func (m *Model) previewKey(t *tab, d *dialog, k tea.KeyPressMsg, chord string) tea.Cmd {
	if m.searching != "" {
		return m.viSearchKey(t, k, chord)
	}
	p := d.preview
	layout := m.popupGeometry(d)
	// Resizing can make the old scroll offset exceed the last full page.
	d.selected = layout.start
	pane := m.previewPane(d, layout)
	match := func(a string) bool { return m.cfg.Keys.Match(a, chord) }
	if match("tui.select.cancel") && (p.selection.moved || p.cursor.vi.Pending() != "") {
		return m.readingKey(t, pane, "escape", "")
	}
	if p.cursor.vi.Pending() == "" {
		switch {
		case chord == "a" && !p.selection.moved:
			t.dialogs = t.dialogs[1:]
			if p.cwd == m.tabDirectory(t) {
				return m.referenceTreeFile(t, p.path, false)
			}
			return m.focus(t)
		case chord == "ctrl+j" && m.cfg.Keys.ViDefault("", chord):
			t.dialogs = t.dialogs[1:]
			return m.leaveReading(t)
		case chord == "i" && !p.selection.moved:
			t.dialogs = t.dialogs[1:]
			return m.paneKey(t, "i", "i")
		case chord == "q" || match("tui.select.cancel") || match("tui.select.confirm") || match("app.sidebar.files"):
			t.dialogs = t.dialogs[1:]
			if match("app.sidebar.files") {
				return tea.Batch(m.toggleFileTree(t), m.focus(t))
			}
			return m.focus(t)
		case match("tui.select.up"):
			return m.readingKey(t, pane, "up", "k")
		case match("tui.select.down"):
			return m.readingKey(t, pane, "down", "j")
		case match("tui.select.pageUp"):
			return m.readingKey(t, pane, "pageup", "")
		case match("tui.select.pageDown"):
			return m.readingKey(t, pane, "pagedown", "")
		}
	}
	return m.readingKey(t, pane, chord, viTextKey(k))
}
