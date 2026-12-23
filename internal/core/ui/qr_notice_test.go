package ui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Same geometry and two-modules-per-cell alphabet as qrcode-terminal's
// small format. The wide bands of spaces are part of the data.
func scanFixture(width int) string {
	row := "█    ▄▀  " + strings.Repeat("█", width-9)
	return strings.Repeat("▄", width) + "\n" + strings.Repeat(row+"\n", width/2)
}

func notifyScan(t *testing.T, m *Model, tab *tab, width int) {
	t.Helper()
	message := "请扫码：\n\n" + scanFixture(width) + "\n\n二维码链接：https://example.invalid/test"
	raw, err := json.Marshal(map[string]string{"method": "notify", "message": message})
	if err != nil {
		t.Fatal(err)
	}
	m.extension(tab, raw)
	if tab.qr == nil || tab.qr.width != width {
		t.Fatal("compact QR notification not recognized")
	}
}

func TestQRNoticePreservesCellsAndWaitsAcrossResize(t *testing.T) {
	m := testModel(t, `{"app.interrupt":"alt+x"}`)
	tab := m.current()
	ctx, done := tab.promptContext("/fixture-plugin login")
	defer done()
	tab.sending, tab.awaitingStart = true, true
	notifyScan(t, m, tab, 39)
	if !tab.waitingForScan() || tab.pendingSlash.timeout.Stop() || ctx.Err() != nil {
		t.Fatal("interactive wait still has the normal prompt timeout")
	}
	later := time.Now().Add(5 * time.Minute)
	for _, size := range [][2]int{{132, 36}, {80, 24}, {39, 21}, {38, 30}, {80, 20}, {132, 36}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		box, ok := m.toastBox(tab, later)
		if !ok || box.x < 0 || box.x+box.width > m.mainWidth() || box.height > m.height {
			t.Fatalf("code missing or outside view at %v", size)
		}
		for _, row := range box.rows {
			if ansi.StringWidth(row) != box.width {
				t.Fatalf("incorrect row width at %v: %q", size, row)
			}
		}
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "alt+x 取消") {
			t.Fatal("scan does not show the actual interrupt binding")
		}
		if size[0] < 39 || size[1] < 21 {
			if !strings.Contains(view, "请放大") || strings.Contains(view, "▄▄▄▄") {
				t.Fatal("undersized pane showed a partial code")
			}
			continue
		}
		expected := strings.Split(strings.TrimSpace(scanFixture(39)), "\n")
		lines := strings.Split(view, "\n")
		x := m.mainScreenX() + box.x + (box.width-39)/2
		for i, row := range lines {
			if strings.Contains(row, expected[0]) {
				lines = lines[i:]
				break
			}
		}
		for i, want := range expected {
			if i >= len(lines) || ansi.Cut(lines[i], x, x+39) != want {
				t.Fatalf("row %d shifted or changed at %v:\n%s", i, size, view)
			}
		}
		styled := strings.Join(box.rows, "\n")
		if !strings.Contains(styled, "48;2;0;0;0") || !strings.Contains(styled, "38;2;255;255;255") {
			t.Fatal("scan contrast depends on the terminal theme")
		}
		m.mouse(tea.Mouse{X: box.x + 1, Y: box.y + 2, Button: tea.MouseLeft})
		if !tab.waitingForScan() || tab.selection.dragging {
			t.Fatal("click hid a pending code or reached the transcript")
		}
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "https://example.invalid/test") {
		t.Fatal("caption lost despite available room")
	}
	other := m.addTab("")
	if _, visible := m.toastBox(other, later); visible {
		t.Fatal("background scan leaked into a different tab")
	}
	tab.notify("请在手机确认")
	if !tab.waitingForScan() {
		t.Fatal("progress notification lost pending code")
	}
	notifyScan(t, m, tab, 43)
	tab.dialogs = []*dialog{m.newDialog("input", "dialog", "")}
	if _, visible := m.toastBox(tab, later); visible {
		t.Fatal("code obscured a dialog")
	}
	tab.dialogs = nil
	tab.notify("已完成")
	m.reply(tab, replyMsg{op: "prompt", slash: tab.pendingSlash, data: json.RawMessage(`{"disposition":"handled"}`)})
	if tab.qr != nil || tab.pendingSlash != nil || tab.ownRunActive() || tab.toast.text != "已完成" {
		t.Fatal("prompt completion did not release just the scan")
	}
}

func TestQRNoticeSafetyAndStandaloneDismissal(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	now := time.Now()
	for _, text := range []string{"loading ▄▄▄▄▄▄▄▄", strings.Replace(scanFixture(39), "▀", "a", 1), strings.TrimSuffix(scanFixture(39), "█\n")} {
		tab.notifyAt(text, now)
		if tab.qr != nil {
			t.Fatal("malformed matrix mistaken for a code")
		}
	}
	tab.notifyAt("\x1b]52;c;EVIL\a\n"+scanFixture(39)+"\x1b[31mcaption", now)
	box, ok := m.toastBox(tab, now.Add(time.Minute))
	if !ok || strings.Contains(strings.Join(box.rows, ""), "EVIL") || tab.qr.caption != "caption" {
		t.Fatal("unsanitized scan content")
	}
	m.mouse(tea.Mouse{X: box.x, Y: box.y, Button: tea.MouseLeft})
	if tab.qr != nil {
		t.Fatal("standalone QR notification not dismissible")
	}
}

func TestScanInterruptAllowsCooperativeCompletion(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, wire := fakeClient(t)
	tab.client = client
	tab.cycle.phase = cycleActive
	prompt := m.sendPrompt(tab, "/fixture-plugin login", nil, false, true)
	notifyScan(t, m, tab, 39)
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	if cmd := m.key(esc); cmd != nil || !tab.waitingForScan() || !tab.pendingSlash.cancelAfter.IsZero() || tab.interruptRequested {
		t.Fatal("first Escape should leave the QR command running")
	}
	ack := commandResult(m.key(esc)).(replyMsg)
	m.Update(ack)
	wait := tab.pendingSlash
	if ack.op != "abort" || wait.cancelAfter.IsZero() || !tab.waitingForScan() {
		t.Fatal("interrupt did not try normal abort first")
	}
	m.onTick(wait.cancelAfter.Add(-time.Second))
	if tab.cycle.phase != cycleActive {
		t.Fatal("closed before grace period")
	}
	// Simulate the extension returning normally during the abort grace period.
	reply := prompt().(replyMsg)
	reply.data = json.RawMessage(`{"disposition":"handled"}`)
	m.Update(reply)
	m.onTick(wait.cancelAfter.Add(time.Second))
	if tab.client != client || tab.cycle.phase != cycleActive || tab.interruptRequested || tab.ownRunActive() || tab.qr != nil {
		t.Fatal("late interrupt restarted an already completed command")
	}
	if wireRecords(t, wire, 2)[0]["type"] != "abort" {
		t.Fatal("missing native abort")
	}
}

func TestScanInterruptGuardsTemporaryHistoryAndActiveRuns(t *testing.T) {
	m := testModel(t, "")
	m.opts.NoSession = true
	tab := m.current()
	tab.client, _ = fakeClient(t)
	tab.cycle.phase = cycleActive
	tab.state.MessageCount = 1
	_, done := tab.promptContext("/fixture-plugin login")
	defer done()
	notifyScan(t, m, tab, 39)
	tab.sending, tab.awaitingStart = true, true
	tab.setValue("a newer draft")
	wait := tab.pendingSlash
	tab.state.Busy = true
	if m.cancelScan(tab, wait, false) != nil || tab.cycle.phase != cycleActive || len(tab.dialogs) != 0 {
		t.Fatal("active model work must not trigger a restart")
	}
	tab.state.Busy = false
	m.cancelScan(tab, wait, false)
	if len(tab.dialogs) != 1 || tab.dialogs[0].cancelScan != wait || tab.cycle.phase != cycleActive {
		t.Fatal("unsaved history was not protected")
	}
	m.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !tab.waitingForScan() || len(tab.dialogs) != 0 {
		t.Fatal("canceling confirmation should keep the scan alive")
	}
	m.cancelScan(tab, wait, false)
	tab.dialogs[0].selected = 1
	m.confirmDialog(tab, tab.dialogs[0])
	if !tab.cycle.restarting || tab.cycle.phase != cycleClosing || tab.qr != nil {
		t.Fatal("confirmation did not start controlled shutdown")
	}
	m.Update(replyMsg{id: tab.id, client: tab.client, op: "prompt", slash: wait, err: context.Canceled, text: "/fixture-plugin login", deferred: true})
	if tab.editor.Value() != "a newer draft" {
		t.Fatal("canceled command restored over the draft")
	}
}
