package ui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
	"pi-goui/internal/core/input"
)

// Keep application actions outside the editor. Dialogs, interrupt, read-only
// guards and transcript search have already had first refusal in key().
func (m *Model) vimKey(t *tab, k tea.KeyPressMsg, chord string) (tea.Cmd, bool) {
	e := &t.editor
	v := &e.Vi
	if t.readOnly() || m.inspectorFullscreen() {
		return nil, false
	}
	key := ""
	switch {
	case k.Code == tea.KeyEscape || chord == "ctrl+[":
		if v.Mode == input.Normal && v.Pending() == "" {
			return nil, false
		}
		key = "esc"
	case v.Mode == input.Insert && v.Pending() == "ctrl+r":
		key = k.Text
		if key == "" {
			key = "esc"
		}
	case v.Mode == input.Insert && chord == "ctrl+r" && m.cfg.Keys.ViDefault("", chord):
		key = chord
	case v.Mode == input.Insert:
		// Ctrl+L belongs to the model picker, even with a nonempty draft.
		action := map[string]string{"ctrl+h": "cursorLeft", "ctrl+j": "cursorDown", "ctrl+k": "cursorUp"}[chord]
		if action == "" || !m.cfg.Keys.ViDefault("tui.editor."+action, chord) {
			return nil, false
		}
		cmd := m.editDraft(t, "tui.editor."+action, k)
		m.resizeEditor(t)
		return cmd, true
	case chord == "ctrl+v" && v.Mode != input.Replace && m.cfg.Keys.ViDefault("app.clipboard.pasteImage", chord):
		key = "ctrl+v"
	case v.Mode == input.Normal && (chord == "ctrl+r" || chord == "ctrl+a" || chord == "ctrl+x") && m.cfg.Keys.ViDefault("", chord):
		if blocked, cmd := m.gateSession(t); blocked {
			return cmd, true
		}
		key = chord
	case k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper|tea.ModMeta|tea.ModHyper) != 0:
		return nil, false
	case k.Code == tea.KeyEnter:
		switch {
		case v.Mode == input.Replace:
			return nil, false
		case v.Pending() != "":
			key = "esc"
		case v.Visual():
			return nil, true
		default:
			key = "enter"
		}
	case v.Mode == input.Replace && k.Code == tea.KeyBackspace:
		key = "backspace"
	default:
		if v.Mode == input.Normal && v.Pending() == "" && (k.Code == tea.KeyUp || k.Code == tea.KeyDown) {
			line := e.Area.LineInfo()
			up := k.Code == tea.KeyUp
			if up && e.Area.Line() == 0 && line.RowOffset == 0 || !up && e.Area.Line() == e.Area.LineCount()-1 && line.RowOffset == line.Height-1 {
				previous := t.historyIndex
				if up {
					m.history(t, -1)
				} else {
					m.history(t, 1)
				}
				if previous != t.historyIndex {
					e.ViKey("esc")
					m.resizeEditor(t)
				}
				return nil, true
			}
		}
		if v.Mode != input.Replace {
			key = map[rune]string{tea.KeyLeft: "h", tea.KeyDown: "j", tea.KeyUp: "k", tea.KeyRight: "l", tea.KeyHome: "0", tea.KeyEnd: "$", tea.KeyBackspace: "h", tea.KeyDelete: "x"}[k.Code]
		}
		if key == "" {
			key = k.Text
		}
		if key == "" && unicode.IsPrint(k.Code) {
			ch := k.Code
			if k.Mod&tea.ModShift != 0 {
				ch = unicode.ToUpper(ch)
			}
			key = string(ch)
		}
		if key == "" {
			return nil, false
		}
		if v.Mode != input.Replace && uniseg.GraphemeClusterCount(key) != 1 {
			return nil, true
		}
	}
	if v.Mode == input.Normal && v.Pending() == "" {
		switch key {
		case "W":
			return m.submit(t, false), true
		case "Q", "B":
			return m.requestCloseSession(t, e.Value() != "" || len(t.images) > 0 || t.imagePending > 0), true
		case "J", "K":
			delta := max(1, m.transcriptHeight(t)/2)
			if key == "K" {
				delta = -delta
			}
			m.scroll(t, delta)
			return nil, true
		case "/":
			m.searching = "find"
			m.search = ""
			return nil, true
		case "n", "N":
			direction := 1
			if key == "N" {
				direction = -1
			}
			m.find(t, direction)
			return nil, true
		}
	}
	before := e.Value()
	cmd := e.ViKey(key)
	m.draftEdited(t, before)
	m.completionHidden = v.Mode != input.Insert
	m.resizeEditor(t)
	return cmd, true
}

func (m *Model) viHint(t *tab) string {
	switch t.pane {
	case sidePane:
		if t.tree.visible {
			return "-- FILES --"
		}
		return "-- SESSIONS --"
	case chatPane, detailPane:
		label := "-- CHAT --"
		if t.pane == detailPane {
			label = "-- DETAIL --"
		}
		if m.readingPane(t).selection.moved {
			return label + "  y 复制"
		}
		return label + "  v 选择  y 复制"
	}
	v := t.editor.Vi
	label := "-- " + v.Label() + " --"
	if pending := v.Pending(); pending != "" {
		return label + "  " + strings.ReplaceAll(pending, " ", "␣")
	}
	if v.Mode == input.Insert && m.cfg.Keys.Overridden("tui.input.submit") {
		return label + "  " + m.compactKey("tui.input.submit", "") + " 发送  " + m.compactKey("tui.input.newLine", "shift+enter") + " 换行"
	}
	return label
}
