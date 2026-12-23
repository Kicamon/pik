package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/render"
)

func treeFixture(t *testing.T, root, name, content string) {
	t.Helper()
	filename := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func runTreeScan(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	msg := commandResult(cmd)
	job, ok := msg.(*treeScan)
	if !ok || job.err != nil {
		t.Fatalf("expected tree scan, got %#v", msg)
	}
	m.Update(job)
}

func TestFileTreeKeyboardPreviewAndReference(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	root := m.tabDirectory(tab)
	treeFixture(t, root, "src/示例 file.go", "package preview\n"+strings.Repeat("// more\n", 60))
	treeFixture(t, root, "README.md", "readme")
	tab.setValue("查看 @./")
	press(m, tea.KeyEscape, 0, "")
	if !tab.editor.CanComplete() || !m.completionHidden {
		t.Fatal("Esc should dismiss file choices before leaving Insert")
	}
	press(m, tea.KeyEscape, 0, "")
	revision := tab.draftRevision
	runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}))
	if tab.pane != sidePane || m.View().Cursor != nil || len(tab.tree.rows) != 2 || tab.tree.rows[0].Path != "src" || len(m.completion(tab)) != 0 {
		t.Fatalf("expected collapsed tree with keyboard focus: %+v", tab.tree)
	}
	runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: 'l', Text: "l"}))
	viType(m, "j")
	cmd := m.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(tab.dialogs) != 1 || tab.dialogs[0].preview == nil {
		t.Fatal("no file preview")
	}
	m.Update(cmd())
	if !strings.Contains(ansi.Strip(m.View().Content), "package preview") || tab.draftRevision != revision {
		t.Fatal("failed to preview the selected file in place")
	}
	viType(m, "j")
	if tab.dialogs[0].preview.cursor.line != 1 {
		t.Fatal("preview did not receive navigation")
	}
	viType(m, "a")
	assertValue(t, tab, `查看 @"src/示例 file.go" `)
	if tab.pane == sidePane || len(tab.dialogs) != 0 || m.View().Cursor == nil || tab.sending || tab.cycle.phase != cycleIdle || tab.draftRevision != revision+1 {
		t.Fatal("reference failed to return to the draft or started a backend")
	}
	press(m, tea.KeyEscape, 0, "")
	press(m, 'e', tea.ModCtrl, "")
	if tab.tree.visible || !strings.Contains(ansi.Strip(m.View().Content), "会话统计") {
		t.Fatal("did not restore session sidebar")
	}
	runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}))
	if tab.tree.selected != 1 || !tab.tree.rows[0].Expanded {
		t.Fatal("lost selected path or expansion on toggle")
	}
	viType(m, "h")
	runTreeScan(t, m, m.key(tea.KeyPressMsg{Code: tea.KeyLeft}))
	if tab.tree.selected != 0 || len(tab.tree.rows) != 2 || tab.tree.rows[0].Expanded {
		t.Fatal("h/left failed to return to the directory and fold it")
	}
	press(m, tea.KeyEscape, 0, "")
	if !tab.tree.visible || tab.pane == sidePane || m.View().Cursor == nil {
		t.Fatal("Esc must restore draft input without removing the tree")
	}
}

func TestFileTreeScopedKeysAndStaleResults(t *testing.T) {
	m := testModel(t, `{"app.sidebar.files":"alt+t"}`)
	tab := m.current()
	tab.setValue("keep")
	treeFixture(t, m.tabDirectory(tab), "old", "old")
	press(m, 'e', tea.ModCtrl, "")
	if tab.tree.visible {
		t.Fatal("original key shadowed user setting")
	}
	stale := m.key(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	tab.state.Cwd = t.TempDir()
	treeFixture(t, tab.state.Cwd, "current", "NEW-BODY")
	runTreeScan(t, m, m.syncFileTree())
	m.Update(stale())
	if len(tab.tree.rows) != 1 || tab.tree.rows[0].Path != "current" {
		t.Fatal("stale workspace scan was applied")
	}
	late := m.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	press(m, tea.KeyEscape, 0, "")
	m.Update(late())
	if len(tab.dialogs) != 0 || strings.Contains(ansi.Strip(m.View().Content), "NEW-BODY") {
		t.Fatal("closed preview reopened")
	}
	tab.cycle.presence.Uncertain = true
	viType(m, "a")
	assertValue(t, tab, "keep")
	tab.cycle.presence.Uncertain = false
	press(m, 'n', tea.ModCtrl, "")
	if len(m.tabs) != 2 || m.current().tree.visible {
		t.Fatal("tree stole Ctrl+N or leaked into another tab")
	}
	press(m, tea.KeyUp, tea.ModCtrl, "")
	if m.current() != tab || !tab.tree.visible {
		t.Fatal("file view should be tab-local")
	}
	m.Update(tea.WindowSizeMsg{Width: 54, Height: 18})
	if m.sidebarWidth() != 0 || tab.pane == sidePane || m.View().Cursor == nil {
		t.Fatal("hidden tree retained keyboard focus")
	}
	assertValue(t, tab, "keep")

	conflict := testModel(t, `{"app.session.new":"ctrl+e"}`)
	press(conflict, 'e', tea.ModCtrl, "")
	if len(conflict.tabs) != 2 || conflict.current().tree.visible {
		t.Fatal("inherited shortcut stole an explicit binding")
	}
}

func TestFileTreeMouseGeometryAndRefresh(t *testing.T) {
	for _, side := range []string{"right", "left"} {
		t.Run(side, func(t *testing.T) {
			m := testModel(t, "")
			tab := m.current()
			m.cfg.SidebarPosition = side
			root := m.tabDirectory(tab)
			for i := range 45 {
				treeFixture(t, root, fmt.Sprintf("file-%02d", i), "example")
			}
			m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
			x := m.sideX() + m.sidebarWidth() - 3
			if m.pointerShapeAt(x, 1) != "pointer" {
				t.Fatal("sidebar switch has no hit target")
			}
			_, cmd := m.Update(tea.MouseClickMsg{X: m.mainScreenX() + x, Y: 1, Button: tea.MouseLeft})
			runTreeScan(t, m, cmd)
			m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			left := m.mainScreenX() + m.sideX()
			y := render.FileTreeStart
			m.Update(tea.MouseWheelMsg{X: left + 6, Y: y, Button: tea.MouseWheelDown})
			if tab.tree.offset != 3 || m.sidebarOffset != 0 || m.sidebarHistory.offset != 0 {
				t.Fatal("tree wheel reached a hidden list")
			}
			m.Update(tea.MouseClickMsg{X: left + 5, Y: y + 1, Button: tea.MouseRight})
			assertValue(t, tab, "@file-04 ")
			treeFixture(t, root, "aaa", "first")
			m.Update(tea.MouseClickMsg{X: left + 2, Y: 1, Button: tea.MouseLeft})
			_, cmd = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
			runTreeScan(t, m, cmd)
			if tab.tree.selected != 5 || tab.tree.rows[5].Path != "file-04" {
				t.Fatal("refresh followed an index rather than the selected path")
			}
			for _, size := range [][2]int{{64, 12}, {80, 24}, {120, 40}} {
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				lines := strings.Split(ansi.Strip(m.View().Content), "\n")
				if len(lines) != size[1] || m.sidebarWidth() < 24 {
					t.Fatalf("tree geometry failed: %v", size)
				}
				for _, line := range lines {
					if ansi.StringWidth(line) != size[0] {
						t.Fatalf("width %d: %q", size[0], line)
					}
				}
			}
		})
	}
}

func TestFileTreeGitAndPreviewSafety(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	treeFixture(t, root, ".gitignore", "build/\n*.secret\n")
	cwd := filepath.Join(root, "project")
	for _, name := range []string{"src/main.go", "src/token.secret", "build/output", "new.go", "node_modules/module"} {
		treeFixture(t, cwd, name, "sample")
	}
	for _, argv := range [][]string{{"init", "-q"}, {"add", "project/src/main.go"}} {
		if _, _, err := gitQuery(context.Background(), root, argv...); err != nil {
			t.Fatal(err)
		}
	}
	treeFixture(t, cwd, "src/main.go", "modified")
	rows, notice, err := scanTree(context.Background(), cwd, map[string]bool{"src": true})
	if err != nil || notice != "" || len(rows) != 3 || rows[0].Git != "•" || rows[1].Git != "M" || rows[2].Git != "?" {
		t.Fatalf("nested workspace ignore/status: %+v %s %v", rows, notice, err)
	}
	treeFixture(t, cwd, "escaped", "ok\x1b]52;c;INJECTED\a\x1b[2Jafter")
	if got := readTreePreview(cwd, "escaped"); got != "okafter" {
		t.Fatalf("preview leaked terminal controls: %q", got)
	}
	treeFixture(t, cwd, "binary", "\x00private")
	if got := readTreePreview(cwd, "binary"); !strings.Contains(got, "二进制") || strings.Contains(got, "private") {
		t.Fatalf("binary content shown: %q", got)
	}
	treeFixture(t, cwd, "large", strings.Repeat("界", 20000)+"HIDDEN-TAIL")
	if got := readTreePreview(cwd, "large"); !strings.Contains(got, "32 KiB") || strings.Contains(got, "HIDDEN-TAIL") {
		t.Fatal("wrong preview size or partial rune")
	}
	treeFixture(t, root, "outside", "PRIVATE")
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(cwd, "link")); err == nil {
		for _, name := range []string{"link", "../outside"} {
			if strings.Contains(readTreePreview(cwd, name), "PRIVATE") {
				t.Fatal("preview escaped cwd")
			}
		}
	}
}
