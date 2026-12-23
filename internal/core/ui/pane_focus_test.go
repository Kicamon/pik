package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/input"
	"pi-goui/internal/core/session"
)

func TestPaneFileTreeKeepEditing(t *testing.T) {
	for _, tc := range []struct {
		side      string
		out, back rune
	}{{"left", 'h', 'l'}, {"right", 'l', 'h'}} {
		t.Run(tc.side, func(t *testing.T) {
			m := testModel(t, "")
			m.cfg.SidebarPosition = tc.side
			tab := m.current()
			treeFixture(t, m.tabDirectory(tab), "src/示例.go", "read only")
			viType(m, "草稿")
			press(m, tea.KeyEscape, 0, "")
			runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}))
			runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: 'l', Text: "l"}))
			viType(m, "j")
			if tab.pane != sidePane || !tab.tree.visible || tab.tree.selected != 1 {
				t.Fatal("Ctrl+e did not focus the expanded tree")
			}
			m.Update(tea.PasteMsg{Content: "NOT-DRAFT"})
			press(m, tc.back, tea.ModCtrl, "")
			if tab.pane != draftPane || tab.editor.Vi.Mode != input.Normal || m.View().Cursor == nil {
				t.Fatal("failed to restore the Normal cursor")
			}
			viType(m, "A继续")
			assertValue(t, tab, "草稿继续")
			if !strings.Contains(ansi.Strip(m.View().Content), "示例.go") || tab.tree.selected != 1 || !tab.tree.rows[0].Expanded {
				t.Fatal("editing the draft closed or reset the tree")
			}
			press(m, tea.KeyEscape, 0, "")
			press(m, 'k', tea.ModCtrl, "")
			press(m, tc.out, tea.ModCtrl, "")
			if tab.pane != sidePane {
				t.Fatal("could not reach the tree from chat")
			}
			press(m, tc.back, tea.ModCtrl, "")
			if tab.pane != chatPane {
				t.Fatal("lost previous main pane")
			}
			press(m, tc.out, tea.ModCtrl, "")
			press(m, 'j', tea.ModCtrl, "")
			if tab.pane != draftPane || !tab.tree.visible {
				t.Fatal("Ctrl+j should reach the draft without toggling visibility")
			}
			press(m, tc.out, tea.ModCtrl, "")
			viType(m, "i插入")
			assertValue(t, tab, "草稿继插入续")
			if tab.pane != draftPane || !tab.tree.visible || tab.sending || tab.cycle.phase != cycleIdle {
				t.Fatal("i did not return to Insert locally")
			}
		})
	}
}

func TestPaneYankAndPaste(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.state.Items = []session.Item{{ID: "user", Role: "user", Text: "你好 e\u0301🧑‍💻"}, {ID: "answer", Role: "assistant", Text: "第一行\n\n第二行"}}
	m.document(tab)
	press(m, tea.KeyEscape, 0, "")
	press(m, 'k', tea.ModCtrl, "")
	yank := func(want string) {
		t.Helper()
		if !tab.selection.moved {
			viType(m, "Y")
		}
		got := clipboardText(t, m.key(tea.KeyPressMsg{Code: 'y', Mod: tea.ModShift, Text: "Y"}))
		if got != want || tab.selection.moved || tab.pane != chatPane {
			t.Fatalf("yank %q, want %q, pane %d", got, want, tab.pane)
		}
		press(m, 'j', tea.ModCtrl, "")
		viType(m, "p")
		assertValue(t, tab, want)
		if tab.sending || tab.cycle.phase != cycleIdle || tab.editor.Vi.Mode != input.Normal {
			t.Fatal("p did more than paste text in Normal mode")
		}
		viType(m, "u")
		assertValue(t, tab, "")
		press(m, 'k', tea.ModCtrl, "")
	}
	yank("第二行")
	viType(m, "Vkk")
	yank("第一行\n\n第二行")
	viType(m, "gg")
	c := m.View().Cursor
	if c == nil || c.Shape != tea.CursorBlock || c.X < m.mainWidth()/2 || c.Y >= m.editorTop(tab) {
		t.Fatalf("hardware cursor not on the right-aligned user content: %+v", c)
	}
	viType(m, "vl")
	yank("你好")
	viType(m, "llvl")
	yank("e\u0301🧑‍💻")
	press(m, 'j', tea.ModCtrl, "")
	viType(m, "\"0p")
	assertValue(t, tab, "e\u0301🧑‍💻")
	press(m, 'n', tea.ModCtrl, "")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "p")
	assertValue(t, m.current(), "")
}

func TestPaneReadingScrollAndResize(t *testing.T) {
	m := testModel(t, "")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 16})
	press(m, tea.KeyEscape, 0, "")
	rows := make([]string, 65)
	for i := range rows {
		rows[i] = fmt.Sprintf("第%02d行", i)
	}
	tab := setDocument(m, strings.Join(rows, "\n"))
	press(m, 'k', tea.ModCtrl, "")
	viType(m, "ggV"+strings.Repeat("j", 27))
	c := m.View().Cursor
	if c == nil || c.Y != transcriptTop+m.transcriptHeight(tab)-1 || tab.offset == 0 || tab.selection.text() != strings.Join(rows[:28], "\n") {
		t.Fatalf("cursor or selection did not scroll: %+v offset=%d selection=%q", c, tab.offset, tab.selection.text())
	}
	press(m, tea.KeyEscape, 0, "")
	if tab.pane != chatPane || tab.selection.moved {
		t.Fatal("first Esc should cancel the selection")
	}
	viType(m, "G")
	if tab.chatCursor.line != len(rows)-1 || !tab.follow {
		t.Fatal("G did not reach latest")
	}
	press(m, 'l', tea.ModCtrl, "")
	if tab.pane != chatPane || len(tab.dialogs) != 0 {
		t.Fatal("narrow window focused hidden sidebar or opened model picker")
	}
	m.Update(tea.WindowSizeMsg{Width: 54, Height: 7})
	if tab.pane != draftPane || m.View().Cursor == nil {
		t.Fatal("invisible chat retained focus")
	}
}

func TestPaneSessionAndInspectorOrder(t *testing.T) {
	m := inspectorFixture(t)
	tab := m.current()
	press(m, tea.KeyEscape, 0, "")
	m.openInspector("write-1")
	for _, step := range []struct {
		key  rune
		want pane
	}{{'l', detailPane}, {'l', sidePane}, {'h', detailPane}, {'h', draftPane}, {'k', chatPane}, {'l', detailPane}, {'h', chatPane}, {'j', draftPane}} {
		press(m, step.key, tea.ModCtrl, "")
		if tab.pane != step.want {
			t.Fatalf("Ctrl+%c got %d, want %d", step.key, tab.pane, step.want)
		}
		c := m.View().Cursor
		if c == nil || c.X < 0 || c.X >= m.width || c.Y < 0 || c.Y >= m.height {
			t.Fatalf("invalid cursor %+v in pane %d", c, tab.pane)
		}
		if tab.pane == detailPane && (c.X < m.mainWidth() || c.X >= m.sideX()) {
			t.Fatalf("cursor outside inspector: %+v", c)
		}
		if tab.pane == sidePane && c.X < m.sideX() {
			t.Fatalf("cursor outside sessions: %+v", c)
		}
	}
	press(m, 'l', tea.ModCtrl, "")
	m.Update(tea.WindowSizeMsg{Width: 55, Height: 19})
	if tab.pane != draftPane || !m.inspectorFullscreen() {
		t.Fatal("compact inspector retained invisible split focus")
	}
}

func TestPaneKeysRespectExplicitBindingsAndReadOnly(t *testing.T) {
	m := testModel(t, `{"app.session.new":"ctrl+l","tui.editor.cursorLineEnd":"ctrl+e"}`)
	first := m.current()
	viType(m, "ab")
	press(m, tea.KeyHome, 0, "")
	press(m, 'e', tea.ModCtrl, "")
	if first.tree.visible || first.editor.Area.Column() != 2 {
		t.Fatal("Ctrl+e stole an explicit editor binding")
	}
	press(m, tea.KeyEscape, 0, "")
	press(m, 'l', tea.ModCtrl, "")
	if m.current() == first || len(m.tabs) != 2 {
		t.Fatal("Ctrl+l stole an explicit session binding")
	}
	tab := setDocument(m, "只读内容")
	tab.cycle.presence.Uncertain = true
	press(m, 'k', tea.ModCtrl, "")
	viType(m, "Y")
	if text := clipboardText(t, m.key(tea.KeyPressMsg{Code: 'y', Mod: tea.ModShift, Text: "Y"})); text != "只读内容" {
		t.Fatal(text)
	}
	press(m, 'j', tea.ModCtrl, "")
	viType(m, "p")
	assertValue(t, tab, "")
	if tab.pane != draftPane || tab.sending {
		t.Fatal("read-only session was mutated")
	}
}

func TestPaneMouseSelectionSharesRegister(t *testing.T) {
	m := testModel(t, "")
	press(m, tea.KeyEscape, 0, "")
	tab := setDocument(m, "已复制")
	m.mouse(tea.Mouse{Button: tea.MouseLeft, Y: transcriptTop})
	m.mouseMotion(tea.Mouse{Button: tea.MouseLeft, X: 2, Y: transcriptTop})
	m.mouseRelease(tea.Mouse{Button: tea.MouseLeft, X: 2, Y: transcriptTop})
	viType(m, "yp")
	assertValue(t, tab, "已复")
}
