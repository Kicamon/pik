package ui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The prompt reply, not agent_settled, completes an interactive slash command.
// Use the request identity so a late reply cannot dismiss a newer code.
type slashWait struct {
	timeout     *time.Timer
	cancelAfter time.Time
}

func (t *tab) promptContext(text string) (context.Context, context.CancelFunc) {
	t.pendingSlash, t.qr = nil, nil
	const timeout = 45 * time.Second
	if !strings.HasPrefix(text, "/") {
		return context.WithTimeout(context.Background(), timeout)
	}
	// Keep the normal RPC timeout until the extension actually presents a
	// code. After that the user, the prompt reply or client shutdown ends it.
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(timeout, cancel)
	t.pendingSlash = &slashWait{timeout: timer}
	return ctx, func() {
		timer.Stop()
		cancel()
	}
}

func (t *tab) waitingForScan() bool { return t.pendingSlash != nil && t.qr != nil }

// Pi's abort stops model work, not arbitrary extension polling. Give the
// normal interrupt a chance first; never recycle a running agent or a tab
// whose command has already returned.
func (m *Model) cancelScan(t *tab, wait *slashWait, confirmed bool) tea.Cmd {
	if !t.waitingForScan() || t.pendingSlash != wait || t.client == nil || t.dead || t.cycle.phase == cycleClosing ||
		t.state.Busy || t.state.Compacting || t.working.Active || len(t.dialogs) != 0 || t.mutation != nil {
		return nil
	}
	wait.cancelAfter = time.Time{}
	if !confirmed && m.opts.NoSession && (t.state.MessageCount > 0 || len(t.state.Items) > 0) {
		t.interruptRequested = false
		t.status = ""
		d := m.newDialog("confirm", "停止扫码并重启 Pi？", "临时会话未保存，重启会丢失当前对话。草稿会保留。")
		d.cancelScan = wait
		d.options = []option{{Label: "继续等待", Value: "no"}, {Label: "停止扫码并重启", Value: "yes"}}
		t.dialogs = append(t.dialogs, d)
		return m.focus(t)
	}
	t.cycle.restarting = true
	return m.closeCycle(t)
}
