package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
	"pi-goui/internal/core/input"
)

// Chords identify application bindings. The Vi parser instead needs the
// actual character (including case, shifted punctuation and joined emoji).
func viTextKey(k tea.KeyPressMsg) string {
	if k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper|tea.ModMeta|tea.ModHyper) != 0 {
		return ""
	}
	if k.Text != "" {
		return k.Text
	}
	if !unicode.IsPrint(k.Code) {
		return ""
	}
	ch := k.Code
	if k.Mod&tea.ModShift != 0 {
		ch = unicode.ToUpper(ch)
	}
	return string(ch)
}

func (m *Model) paneVi(t *tab) *input.ViState {
	if m.inspectorFullscreen() {
		return &m.inspector.cursor.vi
	}
	switch t.pane {
	case sidePane:
		return &t.sideVi
	case chatPane:
		return &t.chatCursor.vi
	case detailPane:
		return &m.inspector.cursor.vi
	default:
		return &t.editor.Vi
	}
}

// Window commands are only recognized at a command boundary. In particular,
// the second key of a leader sequence must never be redispatched as bare W.
func (m *Model) viWindowKey(t *tab, k tea.KeyPressMsg, chord string) (tea.Cmd, bool) {
	v := m.paneVi(t)
	if t.pane == draftPane && (v.Mode != input.Normal || m.inspectorFullscreen()) {
		return nil, false
	}
	if !m.cfg.Keys.ViDefault("", chord) {
		v.CancelPending()
		return nil, false
	}
	if v.Pending() == " " {
		key := viTextKey(k)
		if t.pane == draftPane && (key == "c" || key == " ") {
			return nil, false
		}
		v.CancelPending()
		switch key {
		case "e":
			if !m.cfg.Keys.Overridden("app.sidebar.files") {
				return m.toggleFileTree(t), true
			}
		case "m":
			if m.cfg.Keys.Match("app.model.select", "space m") {
				return m.requestCall(t, "get_available_models", nil), true
			}
		case "W":
			m.nextPane(t)
		}
		return nil, true
	}
	if v.Pending() != "" {
		return nil, false
	}
	if chord == "space" && t.pane != draftPane {
		v.ReadKey(" ", input.Normal)
		return nil, true
	}
	if (chord == "left" || chord == "right" || chord == "up" || chord == "down") && t.pane != sidePane && (t.pane == draftPane || !m.readingPane(t).selection.moved) && m.sizePane(t, chord) {
		return nil, true
	}
	return nil, false
}

// Keep application actions outside the editor. Dialogs, interrupt, read-only
// guards and transcript search have already had first refusal in key().
func (m *Model) vimKey(t *tab, k tea.KeyPressMsg, chord string) (tea.Cmd, bool) {
	e := &t.editor
	v := &e.Vi
	if t.readOnly() || m.inspectorFullscreen() {
		return nil, false
	}
	if chord != "escape" && !m.cfg.Keys.ViDefault("", chord) {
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
		key = viTextKey(k)
		if key == "" {
			key = "esc"
		}
	case v.Mode == input.Insert && chord == "ctrl+r":
		key = chord
	case v.Mode == input.Insert:
		action := map[string]string{"ctrl+h": "cursorLeft", "ctrl+j": "cursorDown", "ctrl+k": "cursorUp", "ctrl+l": "cursorRight", "ctrl+a": "cursorLineStart", "ctrl+e": "cursorLineEnd"}[chord]
		if action == "" || m.cfg.Keys.Overridden("tui.editor."+action) {
			return nil, false
		}
		cmd := m.editDraft(t, "tui.editor."+action, k)
		m.resizeEditor(t)
		return cmd, true
	case chord == "ctrl+v" && v.Mode != input.Replace && !m.cfg.Keys.Overridden("app.clipboard.pasteImage"):
		key = chord
	case v.Mode == input.Normal && (chord == "ctrl+r" || chord == "ctrl+a" || chord == "ctrl+x"):
		if blocked, cmd := m.gateSession(t); blocked {
			return cmd, true
		}
		key = chord
	case v.Mode != input.Replace && (chord == "ctrl+d" || chord == "ctrl+u" || chord == "ctrl+f" || chord == "ctrl+b"):
		key = chord
	case k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper|tea.ModMeta|tea.ModHyper) != 0:
		if v.Pending() != "" {
			v.CancelPending()
			if !m.cfg.Keys.Match("app.session.previous", chord) && !m.cfg.Keys.Match("app.session.next", chord) && !m.cfg.Keys.Match("app.session.new", chord) {
				return nil, true
			}
		}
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
		if v.Mode != input.Replace {
			key = map[rune]string{tea.KeyLeft: "h", tea.KeyDown: "j", tea.KeyUp: "k", tea.KeyRight: "l", tea.KeyHome: "0", tea.KeyEnd: "$", tea.KeyBackspace: "h", tea.KeyDelete: "x"}[k.Code]
		}
		if key == "" {
			key = viTextKey(k)
		}
		if key == "" {
			v.CancelPending()
			return nil, false
		}
		if v.Mode != input.Replace && uniseg.GraphemeClusterCount(key) != 1 {
			v.CancelPending()
			return nil, true
		}
	}
	if v.Mode != input.Replace && v.Pending() == "" && (key == "/" || key == "?") {
		m.searching, m.search = key, ""
		return nil, true
	}
	if v.Mode == input.Normal && (key == "J" || key == "K") {
		count, err := strconv.Atoi(v.Pending())
		if v.Pending() == "" || err == nil {
			v.CancelPending()
			delta := max(1, m.transcriptHeight(t)/2) * min(9999, max(1, count))
			if key == "K" {
				delta = -delta
			}
			m.scroll(t, delta)
			return nil, true
		}
	}
	if v.Mode == input.Normal && v.Pending() == "" {
		switch key {
		case "W":
			return m.submit(t, false), true
		case "Q", "B":
			if t.editor.Value() != "" || len(t.images) > 0 || t.imagePending > 0 || t.canInterrupt() || t.pendingSlash != nil {
				d := m.newDialog("confirm", "关闭当前会话？", "未发送的草稿和附件将丢失，运行中的任务会停止。")
				d.closeViaVi = true
				d.options = []option{{Label: "取消", Value: "no"}, {Label: "关闭会话", Value: "yes"}}
				t.dialogs = append(t.dialogs, d)
				return m.focus(t), true
			}
			return m.closeSession(t), true
		}
	}
	if put, ok := v.TakeClipboardPut(key); ok {
		return m.requestViPut(t, put), true
	}
	before := e.Value()
	cmd := e.ViKey(key)
	m.draftEdited(t, before)
	m.completionHidden = v.Mode != input.Insert
	m.resizeEditor(t)
	return cmd, true
}

// Reader feedback lives in the existing footer/position row. Avoid
// materializing a multi-message selection on each streaming frame.
func (p readingPane) hint() string {
	if pending := p.cursor.vi.Pending(); pending != "" {
		return strings.ReplaceAll(pending, " ", "<leader>")
	}
	s := p.selection
	if !s.moved {
		return ""
	}
	a, b := s.ordered()
	rows := b.line - a.line + 1
	if s.block {
		left, right := s.blockColumns()
		return fmt.Sprintf("VISUAL BLOCK  %d×%d", rows, right-left)
	}
	if s.linewise || rows > 1 {
		return fmt.Sprintf("VISUAL  %d 行", rows)
	}
	return fmt.Sprintf("VISUAL  %d 字符", uniseg.GraphemeClusterCount(s.text()))
}

func (m *Model) viHint(t *tab) string {
	v := m.paneVi(t)
	label := "-- " + v.Label() + " --"
	switch t.pane {
	case sidePane:
		label = "-- SESSIONS --"
		if t.tree.visible {
			label = "-- FILES --"
		}
	case chatPane, detailPane:
		label = "-- CHAT --"
		if t.pane == detailPane {
			label = "-- DETAIL --"
		}
		if hint := m.readingPane(t).hint(); hint != "" {
			return label + "  " + hint
		}
		return label
	}
	if pending := v.Pending(); pending != "" {
		return label + "  " + strings.ReplaceAll(pending, " ", "<leader>")
	}
	if t.pane != draftPane {
		return label
	}
	if v.Visual() {
		rows, size := t.editor.SelectionSize()
		switch v.Mode {
		case input.VisualBlock:
			return fmt.Sprintf("%s  %d×%d", label, rows, size)
		case input.VisualLine:
			return fmt.Sprintf("%s  %d 行", label, rows)
		default:
			return fmt.Sprintf("%s  %d 字符", label, size)
		}
	}
	if v.Mode == input.Insert && m.cfg.Keys.Overridden("tui.input.submit") {
		return label + "  " + m.compactKey("tui.input.submit", "") + " 发送  " + m.compactKey("tui.input.newLine", "shift+enter") + " 换行"
	}
	return label
}
