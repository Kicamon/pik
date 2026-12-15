package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/render"
	"pi-goui/internal/core/session"
)

type dashboardState struct {
	checked  time.Time
	cancel   context.CancelFunc
	cache    session.ActivityCache
	activity *session.Activity
	failed   bool
}

type activityMsg struct {
	activity session.Activity
	cache    session.ActivityCache
	err      error
}

// One local scan is shared by all blank tabs. Nothing is sent to the agent.
func (m *Model) requestActivity(now time.Time) tea.Cmd {
	d := &m.dashboard
	if m.opts.NoSession || d.cancel != nil || m.current() == nil || !m.showStartupInfo(m.current()) {
		return nil
	}
	if now.Sub(d.checked) < time.Minute && d.checked.YearDay() == now.YearDay() {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.checked, d.cancel = now, cancel
	cache, root := d.cache, m.cfg.AgentDir
	return func() tea.Msg {
		a, next, err := cache.Refresh(ctx, root, now)
		return activityMsg{a, next, err}
	}
}
func (m *Model) receiveActivity(msg activityMsg) {
	d := &m.dashboard
	if d.cancel == nil {
		return
	}
	d.cancel()
	d.cancel = nil
	d.failed = msg.err != nil
	if !d.failed {
		d.activity, d.cache = &msg.activity, msg.cache
	}
	for _, t := range m.tabs {
		if m.showStartupInfo(t) {
			t.invalidateDocument()
		}
	}
}

func (m *Model) dashboardView(t *tab) string {
	d := &m.dashboard
	view := render.Dashboard{
		Date: d.checked, Activity: d.activity, Directory: m.tabDirectory(t),
		Shortcuts: [][2]string{
			{"Esc / i", "普通 / 插入"}, {"Esc → W", "发送消息"},
			{m.compactKey("app.model.select", ""), "选择模型"}, {m.compactKey("app.thinking.cycle", ""), "切换思考强度"},
			{"/resume", "恢复会话"}, {"/hotkeys", "全部快捷键"},
		},
	}
	if view.Date.IsZero() {
		view.Date = time.Now()
	}
	if m.gitCwd == view.Directory {
		view.Git = m.gitInfo
		view.GitReady = true
	}
	switch {
	case m.opts.NoSession:
		view.HistoryStatus = "临时会话 · 不读取活动历史"
		view.Activity = nil
	case d.failed:
		view.HistoryStatus = "历史读取失败，稍后自动重试"
	case d.activity == nil:
		view.HistoryStatus = "正在读取本地会话…"
	}
	rows, grid := view.Layout(m.mainWidth(), m.transcriptHeight(t), m.cfg.Theme)
	t.activityGrid = grid
	return strings.Join(rows, "\n")
}

// The status row is already reserved, so inspecting a cell cannot change
// either the visible date or the location of the editor.
func (m *Model) dashboardHint(t *tab) string {
	if len(t.dialogs) > 0 || t.selection.dragging || m.panelResize.dragging || m.searching != "" {
		return ""
	}
	h := &m.sidebarHistory
	height := m.transcriptHeight(t)
	if h.pointerKnown && h.pointerX >= 0 && h.pointerX < m.mainWidth() && h.pointerY >= transcriptTop && h.pointerY < transcriptTop+height {
		if day, count, ok := t.activityGrid.Cell(h.pointerX, h.pointerY-transcriptTop+t.offset); ok {
			return m.paint(fmt.Sprintf("%s · %d 轮", day.Format("2006-01-02"), count), m.cfg.Theme.Accent)
		}
	}
	if t.doc.LineCount() > height {
		return m.paint("滚轮滚动 · 普通模式 J/K 翻页", m.cfg.Theme.Muted)
	}
	return ""
}
