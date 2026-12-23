package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/input"
)

func viType(m *Model, keys string) {
	for _, k := range keys {
		press(m, k, 0, string(k))
	}
}

func viSubmit(m *Model) tea.Cmd {
	m.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	return m.key(tea.KeyPressMsg{Code: 'w', Mod: tea.ModShift, Text: "W"})
}

func TestGouiEnterAndModelPickerWithDraft(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.client, _ = fakeClient(t)
	viType(m, "中文")
	press(m, tea.KeyEnter, 0, "")
	viType(m, "  xyz")
	assertValue(t, tab, "中文\n  xyz")
	if tab.editor.Area.Height() != 2 || tab.sending {
		t.Fatal("Enter must grow the editor without sending")
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, " ")
	if msg := commandResult(m.key(tea.KeyPressMsg{Code: 'm', Text: "m"})).(replyMsg); msg.op != "get_available_models" {
		t.Fatal(msg.op)
	}
	viType(m, "ggl")
	press(m, tea.KeyEnter, 0, "")
	if tab.editor.Area.Line() != 1 || tab.editor.Area.Column() != 0 || tab.editor.Vi.Mode != input.Normal || tab.sending {
		t.Fatal("normal Enter should move to the next line's start")
	}
	viType(m, "ggvl")
	if text := clipboardText(t, m.key(tea.KeyPressMsg{Code: 'y', Mod: tea.ModShift, Text: "Y"})); text != "中文" {
		t.Fatal(text)
	}
	viType(m, "Gp")
	assertValue(t, tab, "中文\n  xyz中文")
}

func TestExplicitDraftSubmitBinding(t *testing.T) {
	m := testModel(t, `{"tui.input.submit":"alt+s"}`)
	tab := m.current()
	tab.client, _ = fakeClient(t)
	viType(m, "draft")
	if msg := commandResult(m.key(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})).(replyMsg); msg.op != "prompt" {
		t.Fatal(msg.op)
	}
	assertValue(t, tab, "")
}

func TestViInsertRemapsAndRealCursor(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.setValue("中文\n甲乙")
	m.resizeEditor(tab)
	for _, tc := range []struct {
		key      rune
		row, col int
	}{
		{'h', 1, 1}, {'k', 0, 1}, {'a', 0, 0}, {'j', 1, 0}, {'l', 1, 1}, {'e', 1, 2},
	} {
		press(m, tc.key, tea.ModCtrl, "")
		if tab.editor.Area.Line() != tc.row || tab.editor.Area.Column() != tc.col || tab.editor.Value() != "中文\n甲乙" {
			t.Fatalf("Ctrl+%c: %q at %d,%d", tc.key, tab.editor.Value(), tab.editor.Area.Line(), tab.editor.Area.Column())
		}
	}
	press(m, tea.KeyEnd, 0, "")
	if tab.editor.Area.Column() != 2 {
		t.Fatal("End did not move to the end of the line")
	}
	if c := m.View().Cursor; c == nil || c.Shape != tea.CursorBar {
		t.Fatal("missing insert cursor")
	}
	press(m, tea.KeyEscape, 0, "")
	if c := m.View().Cursor; c == nil || c.Shape != tea.CursorBlock || c.X != 4 {
		t.Fatalf("normal cursor: %+v", c)
	}
	viType(m, "2d")
	if !strings.Contains(ansi.Strip(m.inputFooter(tab).text), "-- NORMAL --  2d") {
		t.Fatal("operator missing from footer")
	}
	press(m, tea.KeyEscape, 0, "")
	if tab.editor.Vi.Pending() != "" || tab.editor.Vi.Mode != input.Normal {
		t.Fatal("Esc didn't cancel operator")
	}
}

func TestViDispatchRespectsOverridesDialogsAndSessions(t *testing.T) {
	m := testModel(t, `{"app.session.new":"ctrl+l","tui.editor.cursorLeft":[]}`)
	first := m.current()
	viType(m, "draft")
	press(m, 'h', tea.ModCtrl, "")
	if first.editor.Area.Column() != 5 {
		t.Fatal("disabled action still active")
	}
	press(m, 'l', tea.ModCtrl, "")
	second := m.current()
	if second == first {
		t.Fatal("explicit shortcut shadowed")
	}
	second.setValue("second")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "0d")
	m.activate(0)
	viType(m, "W")
	assertValue(t, first, "draftW")
	m.activate(1)
	if second.editor.Vi.Pending() != "" {
		t.Fatal("tab switch retained unfinished operator")
	}
	viType(m, "dw")
	assertValue(t, second, "")
	viType(m, "u")
	assertValue(t, second, "second")
	second.dialogs = []*dialog{m.newDialog("input", "对话框", "")}
	press(m, tea.KeyEscape, 0, "")
	if len(second.dialogs) != 0 || second.editor.Vi.Mode != input.Normal {
		t.Fatal("modal cancellation escaped to editor")
	}
	second.cycle.presence.Busy = true
	viType(m, "0dd")
	assertValue(t, second, "second")
}

func TestViClipboardVisualAndSubmit(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, wire := fakeClient(t)
	tab.client = client
	viType(m, "hello 你好")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "0Y")
	if got := clipboardText(t, m.key(tea.KeyPressMsg{Code: 'y', Mod: tea.ModShift, Text: "Y"})); got != "hello 你好\n" {
		t.Fatal(got)
	}
	viType(m, "ca")
	if tab.editor.Vi.Pending() != "ca" {
		t.Fatal("ca did not wait for an object")
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, "wviw")
	if tab.editor.Area.SelectedText() != "你好" {
		t.Fatal(tab.editor.Area.SelectedText())
	}
	m.Update(tea.PasteMsg{Content: "WQ"})
	assertValue(t, tab, "hello WQ")
	msg := commandResult(m.key(tea.KeyPressMsg{Code: 'w', Mod: tea.ModShift})).(replyMsg)
	if msg.op != "prompt" || tab.editor.Vi.Mode != input.Normal || tab.editor.Value() != "" {
		t.Fatal("W did not start a fresh prompt")
	}
	if got := wireRecords(t, wire, 1)[0]["message"]; got != "hello WQ" {
		t.Fatal(got)
	}
}

func TestViInsertRegisterAndLeader(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	viType(m, "你好 world")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "0yiwA")
	press(m, 'r', tea.ModCtrl, "")
	viType(m, "0")
	assertValue(t, tab, "你好 world你好")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "u cc")
	assertValue(t, tab, "# 你好 world")
	viType(m, " cc")
	assertValue(t, tab, "你好 world")
}

func TestViVisualBlockAndHistory(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.history = []string{"older", "last"}
	tab.setValue("draft")
	press(m, tea.KeyUp, 0, "")
	assertValue(t, tab, "last")
	press(m, tea.KeyDown, 0, "")
	assertValue(t, tab, "draft")
	press(m, tea.KeyEscape, 0, "")
	if tab.editor.Vi.Mode != input.Normal {
		t.Fatal("history changed mode")
	}
	tab.setValue("中文\n测试")
	m.resizeEditor(tab)
	press(m, tea.KeyEscape, 0, "")
	viType(m, "gg")
	press(m, 'v', tea.ModCtrl, "")
	viType(m, "j")
	if tab.editor.Vi.Mode != input.VisualBlock || !strings.Contains(tab.editor.View(), "48;") || tab.imagePending != 0 {
		t.Fatal("visual block failed or requested image")
	}
	viType(m, "I列")
	press(m, tea.KeyEscape, 0, "")
	assertValue(t, tab, "列中文\n列测试")
}
