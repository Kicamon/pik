package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/input"
	"pi-goui/internal/core/render"
)

// The sidebar occupies one column regardless of its contents. The transcript
// and draft share a column; remember which one to return to across a split.
type pane uint8

const (
	draftPane pane = iota
	chatPane
	sidePane
	detailPane
)

func (m *Model) setPane(t *tab, dest pane) {
	if dest == t.pane {
		return
	}
	if t.pane == chatPane || t.pane == draftPane {
		t.mainPane = t.pane
	}
	m.paneVi(t).CancelPending()
	t.interruptUntil = time.Time{}
	if t.pane == chatPane {
		t.selection = transcriptSelection{}
	}
	if t.pane == detailPane {
		m.inspector.selection = transcriptSelection{}
	}
	t.pane = dest
	t.footerHover.active = ""
	m.sidebarHistory.tooltip = nil
	m.extensionControls.Hover = false
	m.clampScroll(t)
	switch dest {
	case sidePane:
		if !t.tree.visible {
			layout := m.sidebarLayout()
			t.sideRow = layout.SessionsStart + (m.active-m.sidebarOffset)*render.SidebarSessionRows
			if t.sideRow >= m.height-1 || t.sideRow < layout.SessionsStart {
				t.sideRow = layout.NewRow
			}
		}
	case chatPane, detailPane:
		if dest == detailPane {
			m.inspectorRows()
		}
		p := m.readingPane(t)
		p.align()
	}
}

func (m *Model) syncPane() {
	t := m.current()
	if t == nil {
		return
	}
	if (t.pane == sidePane && m.sidebarWidth() == 0) || (t.pane == detailPane && (m.detailWidth() == 0 || m.inspectorBodyHeight() == 0)) ||
		(t.pane == chatPane && (m.height < 8 || m.inspectorFullscreen())) {
		m.setPane(t, draftPane)
	}
}

// Capture the four Ctrl chords even when there is no neighbor: a missed
// motion must never delete a line, insert a newline, or open the model menu.
func (m *Model) movePane(t *tab, key string) bool {
	if t.pane == draftPane && t.editor.Vi.Mode != input.Normal && !t.readOnly() {
		return false
	}
	if (key != "ctrl+h" && key != "ctrl+j" && key != "ctrl+k" && key != "ctrl+l") || !m.cfg.Keys.ViDefault("", key) {
		return false
	}
	if m.inspectorFullscreen() {
		return true
	}
	switch key {
	case "ctrl+k":
		if m.height >= 8 {
			m.setPane(t, chatPane)
		}
	case "ctrl+j":
		m.setPane(t, draftPane)
	default:
		// Build the actual on-screen order, not a fixed left-sidebar map.
		main := t.mainPane
		if t.pane == draftPane || t.pane == chatPane {
			main = t.pane
		}
		var columns []pane
		left := m.cfg.SidebarPosition == "left"
		if left && m.sidebarWidth() > 0 {
			columns = append(columns, sidePane)
		}
		columns = append(columns, main)
		if m.detailWidth() > 0 && m.inspectorBodyHeight() > 0 {
			columns = append(columns, detailPane)
		}
		if !left && m.sidebarWidth() > 0 {
			columns = append(columns, sidePane)
		}
		i := slices.Index(columns, t.pane)
		if key == "ctrl+h" {
			i--
		} else {
			i++
		}
		if i >= 0 && i < len(columns) {
			m.setPane(t, columns[i])
		}
	}
	return true
}

func (m *Model) nextPane(t *tab) {
	if m.inspectorFullscreen() {
		return
	}
	order := []pane{draftPane}
	if m.height >= 8 {
		order = append(order, chatPane)
	}
	if m.detailWidth() > 0 && m.inspectorBodyHeight() > 0 {
		order = append(order, detailPane)
	}
	if m.sidebarWidth() > 0 {
		order = append(order, sidePane)
	}
	i := slices.Index(order, t.pane)
	m.setPane(t, order[(i+1)%len(order)])
}

func (m *Model) leaveReading(t *tab) tea.Cmd {
	m.setPane(t, draftPane)
	if t.editor.Vi.Mode != input.Normal {
		t.editor.Vi.CancelPending()
		t.editor.ViKey("esc")
		m.resizeEditor(t)
	}
	return m.focus(t)
}

func (m *Model) paneKey(t *tab, chord, text string) tea.Cmd {
	match := func(action string) bool { return m.cfg.Keys.Match(action, chord) }
	switch {
	case match("app.session.new"):
		return m.open("")
	case match("app.session.previous"):
		return m.activate((m.active + len(m.tabs) - 1) % len(m.tabs))
	case match("app.session.next"):
		return m.activate((m.active + 1) % len(m.tabs))
	case match("app.model.select"):
		return m.requestCall(t, "get_available_models", nil)
	case (chord == "i" && m.paneVi(t).Pending() == "" && (t.pane == sidePane || !m.readingPane(t).selection.moved)) || match("tui.input.tab"):
		if m.inspectorFullscreen() {
			m.closeInspector()
		}
		m.setPane(t, draftPane)
		if chord == "i" && t.editor.Vi.Mode != input.Insert {
			if blocked, cmd := m.gateSession(t); blocked {
				return cmd
			}
			t.editor.ViKey("esc")
			t.editor.ViKey("i")
			m.completionHidden = false
			m.resizeEditor(t)
		}
		return m.focus(t)
	}
	if t.pane == sidePane {
		if chord == "escape" || match("tui.select.cancel") {
			if t.sideVi.Pending() != "" {
				t.sideVi.CancelPending()
				return nil
			}
			return m.leaveReading(t)
		}
		if chord == "g" && t.sideVi.Pending() == "" {
			t.sideVi.ReadKey("g", input.Normal)
			return nil
		}
		if t.sideVi.Pending() == "g" {
			t.sideVi.CancelPending()
			if chord != "g" {
				return nil
			}
			chord = "home"
		}
		if t.tree.visible {
			return m.treeKey(t, chord)
		}
		return m.sessionPaneKey(t, chord)
	}
	return m.readingKey(t, m.readingPane(t), chord, text)
}

// Use the very same rows as the session sidebar mouse targets. A keyboard
// selection never lands on a destructive close/delete control.
func (m *Model) sessionPaneKey(t *tab, key string) tea.Cmd {
	l := m.sidebarLayout()
	var rows []int
	for i := range l.HistoryCount {
		rows = append(rows, l.HistoryStart+i*render.SidebarHistoryRows)
	}
	if l.NewRow < m.height-1 {
		rows = append(rows, l.NewRow)
	}
	for i := 0; i < l.Capacity && m.sidebarOffset+i < len(m.tabs); i++ {
		rows = append(rows, l.SessionsStart+i*render.SidebarSessionRows)
	}
	if key == "q" || len(rows) == 0 {
		m.setPane(t, draftPane)
		return nil
	}
	i, exact := slices.BinarySearch(rows, t.sideRow)
	i = min(i, len(rows)-1)
	switch key {
	case "home":
		i = 0
	case "end", "shift+g":
		i = len(rows) - 1
	case "shift+j", "ctrl+d":
		i += max(1, len(rows)/2)
	case "shift+k", "ctrl+u":
		i -= max(1, len(rows)/2)
	case "j", "down":
		i++
	case "k", "up":
		i--
	case "enter":
		if !exact { // Layout changed; show the new target before acting.
			break
		}
		y := rows[i]
		m.setPane(t, draftPane)
		switch {
		case y == l.NewRow:
			return m.open("")
		case y < l.NewRow:
			return m.openRecent(m.sidebarHistoryAt(l.HistoryOffset + (y-l.HistoryStart)/render.SidebarHistoryRows).Path)
		default:
			return m.activate(m.sidebarOffset + (y-l.SessionsStart)/render.SidebarSessionRows)
		}
	}
	t.sideRow = rows[min(max(0, i), len(rows)-1)]
	return nil
}

// Main-pane coordinates are converted to screen coordinates only here.
func (m *Model) paneCursor(t *tab) *tea.Cursor {
	x, y := 0, 0
	switch t.pane {
	case sidePane:
		if t.tree.visible || m.sidebarWidth() == 0 {
			return nil // the tree already paints a full-row cursor
		}
		x, y = m.sideX()+2, min(max(1, t.sideRow), m.height-2)
	case chatPane, detailPane:
		p := m.readingPane(t)
		point := p.visiblePoint()
		x, y = point.cell, point.line-*p.offset
		if t.pane == detailPane {
			x = m.mainWidth() + m.inspectorInset() + min(x, max(0, m.detailWidth()-2*m.inspectorInset()-1))
			y += 2
		} else {
			x = min(x, m.mainWidth()-1)
			y += transcriptTop
		}
	default:
		return nil
	}
	c := tea.NewCursor(x+m.mainScreenX(), y)
	c.Shape, c.Blink = tea.CursorBlock, false
	return c
}
