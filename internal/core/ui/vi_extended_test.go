package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/input"
	"pi-goui/internal/core/render"
	"pi-goui/internal/core/session"
)

func TestViLeaderScopeAndWindowDimensions(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	viType(m, "abcdef")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "0 ")
	if tab.editor.Area.Column() != 0 || !strings.Contains(m.viHint(tab), "<leader>") {
		t.Fatal("leader moved or did not wait")
	}
	viType(m, "Q")
	if len(tab.dialogs) > 0 || m.current() != tab || tab.editor.Vi.Pending() != "" {
		t.Fatal("invalid leader combination escaped")
	}
	for _, dest := range []pane{chatPane, sidePane, draftPane} {
		viType(m, " W")
		if tab.pane != dest || tab.sending || tab.resume.submit != nil {
			t.Fatalf("cycle: got %d want %d", tab.pane, dest)
		}
	}
	h, w := m.editorContentHeight(tab), m.mainWidth()
	press(m, tea.KeyUp, 0, "")
	press(m, tea.KeyRight, 0, "")
	if m.editorContentHeight(tab) != h+5 || m.mainWidth() != w+5 {
		t.Fatalf("size: %d×%d", m.mainWidth(), m.editorContentHeight(tab))
	}
	press(m, tea.KeyDown, 0, "")
	press(m, tea.KeyLeft, 0, "")
	if m.editorContentHeight(tab) != h || m.mainWidth() != w {
		t.Fatal("failed to restore sizes")
	}
	viType(m, "dW")
	assertValue(t, tab, "")
	press(m, 'd', tea.ModCtrl, "")
	if m.current() != tab {
		t.Fatal("Ctrl+d closed a normal draft")
	}
}

func TestViFocusedSearchAndReadOnlyMotions(t *testing.T) {
	m := testModel(t, "")
	tab := setDocument(m, "abc 你好 abc\n\n中文 English\nthird abc")
	viType(m, "first abc next abc")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "0/abc")
	press(m, tea.KeyEnter, 0, "")
	if m.searching != "" || tab.editor.Area.Column() != 6 {
		t.Fatal("not a draft search")
	}
	viType(m, "n")
	if tab.editor.Area.Column() != 15 {
		t.Fatal("next match in draft")
	}
	press(m, 'k', tea.ModCtrl, "")
	viType(m, "gg/abc")
	press(m, tea.KeyEnter, 0, "")
	if tab.chatCursor.cell != 9 || tab.chatCursor.line != 0 || tab.follow {
		t.Fatalf("chat search: %+v", tab.chatCursor)
	}
	viType(m, "n")
	if tab.chatCursor.line != 3 {
		t.Fatal("forward across rows")
	}
	viType(m, "N")
	if tab.chatCursor.line != 0 || tab.chatCursor.cell != 9 {
		t.Fatal("previous across rows")
	}
	viType(m, "#")
	if tab.chatCursor.cell != 0 {
		t.Fatal("backward word search")
	}
	viType(m, "3ggviw")
	if tab.selection.text() != "中文" {
		t.Fatalf("word: %q", tab.selection.text())
	}
	if cmd := m.key(tea.KeyPressMsg{Code: 'y', Text: "y"}); cmd != nil {
		t.Fatal("internal yank requested OS clipboard")
	}
	viType(m, "gv")
	if tab.selection.text() != "中文" {
		t.Fatal("did not restore selection")
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, "dd")
	assertValue(t, tab, "first abc next abc")
	press(m, 'j', tea.ModCtrl, "")
	viType(m, "N")
	if tab.editor.Area.Column() != 6 {
		t.Fatal("chat changed draft search state")
	}
	viType(m, "LP")
	assertValue(t, tab, "first abc next ab中文c")
}

func TestViReaderSelectionFollowsContent(t *testing.T) {
	m := testModel(t, "")
	tab := setDocument(m, "abc\ndef\nghi")
	press(m, tea.KeyEscape, 0, "")
	press(m, 'k', tea.ModCtrl, "")
	viType(m, "gg")
	press(m, 'v', tea.ModCtrl, "")
	viType(m, "2jl")
	if !strings.Contains(m.viHint(tab), "3×2") {
		t.Fatal("missing selection dimensions", m.viHint(tab))
	}
	if got := tab.selection.text(); got != "ab\nde\ngh" {
		t.Fatalf("block: %q", got)
	}
	m.publishDocument(tab, render.Document{DocumentRows: render.TextRows("abc\ndef\nghi appended\nnew")})
	if tab.follow || tab.selection.text() != "ab\nde\ngh" || tab.chatCursor.line != 2 {
		t.Fatal("stream stole selection")
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, "G")
	if !tab.follow {
		t.Fatal("G did not resume follow")
	}
	viType(m, "ggYiw")
	press(m, 'j', tea.ModCtrl, "")
	viType(m, "p")
	assertValue(t, tab, "abc")
}

func TestViFileTreeCleanNavigationAndPreview(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	root := m.tabDirectory(tab)
	treeFixture(t, root, "first.txt", "first")
	contents := strings.Repeat("你好世界", 30) + "\nend"
	treeFixture(t, root, "second.txt", contents)
	press(m, tea.KeyEscape, 0, "")
	viType(m, " ")
	runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: 'e', Text: "e"}))
	check := func() {
		t.Helper()
		screen := ansi.Strip(m.View().Content)
		for _, bad := range []string{"ctrl+e", "a 引用", "i 输入", "点击文件树继续浏览", "Esc 返回"} {
			if strings.Contains(screen, bad) {
				t.Fatalf("found %s", bad)
			}
		}
	}
	check()
	viType(m, "Gg")
	if tab.tree.selected != 1 {
		t.Fatal("g moved before gg")
	}
	viType(m, "g/second")
	press(m, tea.KeyEnter, 0, "")
	if tab.tree.selected != 1 {
		t.Fatal("search tree")
	}
	viType(m, "y")
	press(m, 'j', tea.ModCtrl, "")
	check()
	viType(m, "p")
	assertValue(t, tab, "second.txt")
	m.setPane(tab, sidePane)
	got := clipboardText(t, m.key(tea.KeyPressMsg{Code: 'y', Mod: tea.ModShift, Text: "Y"}))
	if got != filepath.Join(root, "second.txt") {
		t.Fatal(got)
	}
	cmd := m.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(cmd())
	check()
	if m.View().Cursor == nil {
		t.Fatal("missing preview cursor")
	}
	viType(m, "/end")
	press(m, tea.KeyEnter, 0, "")
	if tab.dialogs[0].preview.cursor.line < 1 {
		t.Fatal("search preview")
	}
	viType(m, "ggjV")
	if got := tab.dialogs[0].preview.selection.text(); got != strings.Split(contents, "\n")[0] {
		t.Fatalf("V truncated a wrapped line: %q", got)
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, "yygv")
	if got := tab.dialogs[0].preview.selection.text(); got != strings.Split(contents, "\n")[0] {
		t.Fatalf("yy truncated a wrapped line: %q", got)
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, "ggVG")
	if got := tab.dialogs[0].preview.selection.text(); got != contents {
		t.Fatalf("preview fold: %q", got)
	}
	viType(m, "y")
	press(m, tea.KeyEscape, 0, "")
	press(m, 'j', tea.ModCtrl, "")
	viType(m, "ggVGp")
	assertValue(t, tab, contents)
	m.setPane(tab, sidePane)
	viType(m, "q")
	if tab.tree.visible || tab.pane != sidePane {
		t.Fatal("q did not return to session list")
	}
}

func TestViSystemPutAndStaleClipboard(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "wl-paste"), []byte("#!/bin/sh\nprintf 'WQ中文'"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("WAYLAND_DISPLAY", "test")
	t.Setenv("SSH_TTY", "")
	t.Setenv("SSH_CONNECTION", "")
	press(m, tea.KeyEscape, 0, "")
	viType(m, "\"+")
	cmd := m.key(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m.Update(cmd())
	assertValue(t, tab, "WQ中文")
	if tab.sending || tab.editor.Vi.Mode != input.Normal {
		t.Fatal("clipboard interpreted as commands")
	}
	viType(m, "u\"+")
	cmd = m.key(tea.KeyPressMsg{Code: 'p', Text: "p"})
	viType(m, "i新")
	m.Update(cmd())
	assertValue(t, tab, "新")
}

func TestViOSC52PutIsScoped(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "remote")
	m := testModel(t, "")
	tab := m.current()
	press(m, tea.KeyEscape, 0, "")
	put := func() {
		t.Helper()
		viType(m, "2\"+")
		cmd := m.key(tea.KeyPressMsg{Code: 'p', Text: "p"})
		if cmd == nil {
			t.Fatal("counted put did not request clipboard")
		}
		m.Update(cmd())
		if m.viPut == nil || m.viPut.deadline.IsZero() {
			t.Fatal("missing terminal fallback")
		}
	}
	put()
	viType(m, "i草稿")
	m.Update(tea.ClipboardMsg{Content: "stale"})
	assertValue(t, tab, "草稿")
	press(m, tea.KeyEscape, 0, "")
	put()
	m.Update(tea.ClipboardMsg{Content: "好"})
	assertValue(t, tab, "草稿好好")
	viType(m, "u")
	assertValue(t, tab, "草稿")
}

func TestViCompactInspectorShieldsDraft(t *testing.T) {
	m := inspectorFixture(t)
	tab := m.current()
	viType(m, "draft")
	m.openInspector("write-1")
	m.Update(tea.WindowSizeMsg{Width: 55, Height: 22})
	viType(m, "WQ")
	m.Update(tea.PasteMsg{Content: "not draft"})
	if !m.inspectorFullscreen() || tab.sending || len(tab.dialogs) > 0 {
		t.Fatal("inspector forwarded commands")
	}
	assertValue(t, tab, "draft")
	viType(m, "gg/line-02")
	press(m, tea.KeyEnter, 0, "")
	viType(m, "viw")
	if got := m.inspector.selection.text(); got != "line" {
		t.Fatalf("inspector search and select: %q", got)
	}
	if m.View().Cursor == nil {
		t.Fatal("no inspector cursor")
	}
	viType(m, "y")
	press(m, tea.KeyEscape, 0, "")
	if m.inspectorOpen() {
		t.Fatal("did not close inspector")
	}
	press(m, tea.KeyEscape, 0, "")
	viType(m, "p")
	assertValue(t, tab, "draftline")
}

func TestViToolCodeCopy(t *testing.T) {
	src := "  a := " + strings.Repeat("读", 35) + "\n  b"
	rows := render.ToolRows(render.ToolResultRows(session.Item{Role: "tool", ToolName: "read", Text: src}, testModel(t, "").cfg.Theme, 28))
	for i := range rows.LineCount() {
		if strings.Contains(ansi.Strip(rows.Line(i)), "a :=") {
			s := transcriptSelection{document: rows, moved: true, linewise: true, anchor: textPoint{line: i}, end: textPoint{line: rows.LineCount() - 1}}
			if got := s.text(); got != src {
				t.Fatalf("code copy: %q", got)
			}
			return
		}
	}
	t.Fatal("missing source in tool result")
}
