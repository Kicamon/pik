package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/render"
	"pi-goui/internal/core/session"
)

func TestDashboardEffectiveShortcutsAndFooter(t *testing.T) {
	for _, tc := range []struct{ config, model, thinking string }{
		{"", "space m", "shift+tab"},
		{`{"app.model.select":"alt+m","app.thinking.cycle":"alt+t"}`, "alt+m", "alt+t"},
	} {
		m := testModel(t, tc.config)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		text := m.dashboardView(m.current())
		for _, want := range []string{tc.model, tc.thinking, "/hotkeys", "/resume", "快捷键", "Git Worktree"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q:\n%s", want, text)
			}
		}
		footer := ansi.Strip(m.inputFooter(m.current()).text)
		if !strings.Contains(footer, "-- INSERT --") || strings.Contains(footer, "发送") || strings.Contains(footer, "quit") {
			t.Fatal(footer)
		}
	}
}

func TestDashboardRefreshAndHistoryIsolation(t *testing.T) {
	m := testModel(t, "")
	owner := m.current()
	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	dir := filepath.Join(m.cfg.AgentDir, "sessions", "--test--")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.jsonl"), []byte(`{"type":"session","id":"s1","cwd":"/home/test"}
{"type":"message","timestamp":"2026-12-15T10:00:00Z","message":{"role":"user","content":"SECRET_BODY"}}
{"type":"message","timestamp":"2026-12-15T10:02:00Z","message":{"role":"assistant","model":"本地模型","usage":{"input":23,"output":88}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := m.requestActivity(now)
	if cmd == nil || m.requestActivity(now) != nil {
		t.Fatal("missing or duplicate scan")
	}
	owner.setValue("我的草稿")
	msg := cmd().(activityMsg)
	msg.activity.Partial = true
	m.Update(msg)
	m.Update(gitStatusMsg{cwd: m.tabDirectory(owner), info: &render.GitStatus{Branch: "main", Modified: 1}})
	text := ansi.Strip(owner.doc.FullText())
	for _, want := range []string{"活动", "今日", "轮次", "Git Worktree", "main", "Dirty", "Staged 0", "Modified 1", "Untracked 0", "本地模型", "2026 年 12 月 15 日", "模型使用", "Token 用量", "项目活动", "每日轮次", "快捷键"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s:\n%s", want, text)
		}
	}
	if strings.Contains(text, "安静的工作空间") || strings.Contains(text, "部分历史记录无法读取") {
		t.Fatalf("unexpected dashboard header: %s", text)
	}
	if len(owner.state.Items) != 0 || strings.Contains(text, "SECRET_BODY") || owner.editor.Value() != "我的草稿" || owner.client != nil {
		t.Fatal("history or draft leaked")
	}
	if m.requestActivity(now.Add(time.Second)) != nil {
		t.Fatal("immediate rescan")
	}
	cmd = m.requestActivity(now.Add(time.Minute))
	owner.state.Items = []session.Item{{Role: "user", ID: "x", Text: "实际消息"}}
	m.document(owner)
	m.Update(cmd())
	if strings.Contains(owner.doc.FullText(), "模型使用") || !strings.Contains(owner.doc.FullText(), "实际消息") {
		t.Fatal("late refresh replaced chat")
	}
	m.opts.NoSession = true
	owner.state.Items = nil
	if m.requestActivity(now.Add(time.Hour)) != nil || strings.Contains(m.dashboardView(owner), "本地模型") {
		t.Fatal("temporary session exposed history")
	}
}

func TestDashboardHeatmapHitTesting(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	a := &session.Activity{Today: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)}
	a.Turns[0] = 19
	m.dashboard.activity = a
	for _, size := range [][2]int{{132, 48}, {55, 15}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		tab.offset = 1
		found := false
		for row := 0; row < tab.doc.LineCount(); row++ {
			text := ansi.Strip(tab.doc.Line(row))
			i := strings.Index(text, "█")
			if i < 0 || !strings.HasPrefix(strings.TrimSpace(text), "二") {
				continue
			}
			x := ansi.StringWidth(text[:i])
			m.trackRecentTooltip(x, row-tab.offset)
			if got := ansi.Strip(m.dashboardHint(tab)); got != "2026-12-15 · 19 轮" {
				t.Fatalf("%dx%d: %q", size[0], size[1], got)
			}
			if _, _, ok := tab.activityGrid.Cell(x, row+1); ok {
				t.Fatal("future day is not a cell")
			}
			found = true
			break
		}
		if !found {
			t.Fatal("missing heatmap")
		}
	}
}

func TestDashboardWidthsAndScroll(t *testing.T) {
	m := testModel(t, "")
	owner := m.current()
	m.dashboard.activity = &session.Activity{Today: time.Now(), Models: map[string]int{"a\x1b[2J中\n文": 100}, HasUsage: true}
	for _, width := range []int{1, 4, 10, 20, 51, 65, 76, 90, 97, 120, 170} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 16})
		for _, line := range strings.Split(owner.doc.FullText(), "\n") {
			if ansi.StringWidth(line) > m.mainWidth() || strings.Contains(line, "\x1b[2J") {
				t.Fatalf("%d: %q", width, line)
			}
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 10})
	if owner.offset != 0 {
		t.Fatal("dashboard should start at top")
	}
	m.scroll(owner, 1000)
	if owner.offset == 0 || len(owner.state.Items) != 0 {
		t.Fatal("dashboard not scrollable or added to history")
	}
}
