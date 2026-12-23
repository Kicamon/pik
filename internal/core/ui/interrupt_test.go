package ui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/input"
	rpc "pi-goui/internal/runtime"
)

func TestDoubleEscapeAbortsActiveSessionAfterClosingSearch(t *testing.T) {
	for _, state := range []string{"streaming", "tool", "compacting", "sending", "preflight"} {
		t.Run(state, func(t *testing.T) {
			m := testModel(t, "")
			tab := m.current()
			client, wire := fakeClient(t)
			tab.client = client
			switch state {
			case "streaming", "tool":
				tab.state.Busy = true
			case "compacting":
				tab.state.Compacting = true
			case "sending":
				tab.sending = true
			case "preflight":
				tab.awaitingStart = true
			}
			tab.state.Steering = []string{"keep queue"}
			tab.setValue("/cpt")
			m.searching = "find"
			m.search = "query"
			esc := tea.KeyPressMsg{Code: tea.KeyEscape}
			if cmd := m.key(esc); cmd != nil || tab.interruptRequested || m.searching != "" || !tab.interruptUntil.IsZero() {
				t.Fatal("first Escape should only close search")
			}
			m.key(esc)
			if tab.editor.Vi.Mode != input.Insert || !m.completionHidden || !tab.interruptUntil.IsZero() {
				t.Fatal("completion Escape changed mode or armed interrupt")
			}
			m.key(esc)
			if tab.editor.Vi.Mode != input.Normal || !tab.interruptUntil.IsZero() {
				t.Fatal("mode change armed interrupt")
			}
			if m.key(esc) != nil || !strings.Contains(m.workingLine(tab), "再按一次 Esc") {
				t.Fatal("Normal Escape did not arm interrupt")
			}
			reply := commandResult(m.key(esc)).(replyMsg)
			if reply.op != "abort" || !tab.interruptRequested || !m.completionHidden || m.searching != "" {
				t.Fatalf("did not interrupt %s: %+v", state, reply)
			}
			records := wireRecords(t, wire, 1)
			if records[0]["type"] != "abort" || len(tab.state.Steering) != 1 {
				t.Fatal("interrupt cleared queue or dispatched wrong command")
			}
			if (state == "streaming" || state == "tool") && !tab.state.Busy {
				t.Fatal("abort ack falsely settled agent")
			}
		})
	}
}
func TestEscapeRequiresConsecutivePressesInSameTabAndRun(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.client, _ = fakeClient(t)
	tab.state.Busy = true
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	first := func() {
		t.Helper()
		if cmd := m.key(esc); cmd != nil || tab.interruptRequested || tab.interruptUntil.IsZero() {
			t.Fatal("single Escape aborted, issued a command, or failed to arm")
		}
	}
	viType(m, "保留草稿")
	m.key(esc)
	if !tab.interruptUntil.IsZero() {
		t.Fatal("leaving Insert armed interrupt")
	}
	first()
	if tab.editor.Vi.Mode != input.Normal {
		t.Fatal("first Escape should enter Normal mode while running")
	}
	if cmd := m.key(tea.KeyPressMsg{Code: tea.KeyEscape, IsRepeat: true}); cmd != nil || tab.interruptRequested {
		t.Fatal("holding Escape aborted the task")
	}
	tab.interruptUntil = time.Now().Add(-time.Second)
	first()
	viType(m, "h")
	first()
	m.Update(tea.BlurMsg{})
	first()
	m.addTab("")
	m.activate(0)
	first()
	event(m, tab, `{"type":"agent_settled"}`)
	event(m, tab, `{"type":"agent_start"}`)
	first()
	assertValue(t, tab, "保留草稿")
	if reply := commandResult(m.key(esc)).(replyMsg); reply.op != "abort" || !tab.interruptUntil.IsZero() {
		t.Fatal("valid double Escape did not consume the interrupt")
	}
}

func TestEscapeInDialogAndPaneDoesNotAbort(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.client, _ = fakeClient(t)
	tab.state.Busy = true
	tab.dialogs = []*dialog{m.newDialog("input", "question", "")}
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	m.key(esc)
	if len(tab.dialogs) > 0 || !tab.interruptUntil.IsZero() {
		t.Fatal("dialog cancellation leaked to the global shortcut")
	}
	m.setPane(tab, chatPane)
	m.key(esc)
	if tab.pane != draftPane || tab.interruptRequested {
		t.Fatal("first Escape should leave chat, not abort")
	}
	m.Update(tea.PasteMsg{Content: "more"})
	m.key(esc)
	if tab.interruptRequested {
		t.Fatal("a paste between presses must break the pair")
	}
}

func TestEarlyDoubleEscapeRetriesOnLateAgentStartAndSettles(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, wire := fakeClient(t)
	tab.client = client
	tab.sending = true
	tab.awaitingStart = true
	tab.editor.Vi.Mode = input.Normal
	m.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	first := commandResult(m.key(tea.KeyPressMsg{Code: tea.KeyEscape})).(replyMsg)
	m.reply(tab, first)
	_, cmd := m.Update(eventMsg{id: tab.id, event: rpc.Event{Data: json.RawMessage(`{"type":"agent_start"}`)}})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatal("late agent_start did not schedule retry")
	}
	reply := batch[1]().(replyMsg)
	if reply.op != "abort" {
		t.Fatal(reply.op)
	}
	wireRecords(t, wire, 2)
	if !tab.state.Busy {
		t.Fatal("late active agent was marked idle")
	}
	m.Update(eventMsg{id: tab.id, event: rpc.Event{Data: json.RawMessage(`{"type":"agent_settled"}`)}})
	if tab.state.Busy || tab.interruptRequested || tab.awaitingStart {
		t.Fatal("interrupt state leaked past settled")
	}
}
func TestRapidEscapePairRespectsBindings(t *testing.T) {
	pair := tea.KeyPressMsg{Code: tea.KeyEscape, Mod: tea.ModAlt}
	for _, keys := range []string{"", `{"app.interrupt":"alt+x"}`, `{"app.session.new":"alt+escape"}`} {
		m := testModel(t, keys)
		tab := m.current()
		tab.client, _ = fakeClient(t)
		tab.state.Busy = true
		tab.editor.Vi.Mode = input.Normal
		cmd := m.key(pair)
		if keys == "" {
			if commandResult(cmd).(replyMsg).op != "abort" {
				t.Fatal("back-to-back ESC bytes did not interrupt")
			}
		} else if tab.interruptRequested {
			t.Fatal("rapid Escape interpretation overrode user bindings")
		}
	}
}

func TestEscapeScopeAndRemapping(t *testing.T) {
	m := testModel(t, `{"app.interrupt":"alt+x"}`)
	first := m.current()
	a, wireA := fakeClient(t)
	first.client = a
	first.state.Busy = true
	second := m.addTab("")
	b, _ := fakeClient(t)
	second.client = b
	second.state.Busy = true
	m.activate(0)
	if cmd := m.key(tea.KeyPressMsg{Code: tea.KeyEscape}); cmd != nil {
		t.Fatal("disabled default Escape still aborted")
	}
	reply := commandResult(m.key(tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt})).(replyMsg)
	if reply.id != first.id || reply.op != "abort" {
		t.Fatal(reply)
	}
	wireRecords(t, wireA, 1)
	if second.interruptRequested || !second.state.Busy {
		t.Fatal("other session interrupted")
	}
	first.dialogs = []*dialog{m.newDialog("input", "extension question", "")}
	first.interruptRequested = false
	m.key(tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt})
	if first.interruptRequested {
		t.Fatal("modal cancellation leaked to global interrupt")
	}
}
