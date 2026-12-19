package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestParseCommandCatalogKeepsExtensionAndPromptCommands(t *testing.T) {
	raw := json.RawMessage(`{"commands":[
		{"name":"codex-fast","description":"Fast mode","source":"extension"},
		{"name":"/codex-fast","description":"duplicate","source":"extension"},
		{"name":"","description":"missing name","source":"extension"},
		{"name":"two words","source":"extension"},
		{"name":"fix-tests","description":"Fix failing tests","source":"prompt"},
		{"name":"skill:pdf","description":"PDF helper","source":"skill"}
	]}`)
	got, err := parseCommandCatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != "codex-fast" || got[0].Description != "Fast mode" || got[0].Source != "extension" ||
		got[1].Name != "fix-tests" || got[1].Source != "prompt" || got[2].Name != "skill:pdf" || got[2].Source != "skill" {
		t.Fatalf("unexpected catalog: %#v", got)
	}
}

func TestCommandCatalogAppliesWhileSessionIsBusyAndOwnsClient(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, _ := fakeClient(t)
	other, _ := fakeClient(t)
	tab.client = client
	tab.cycle = sessionCycle{phase: cycleActive, generation: 7}
	tab.state.Busy = true
	tab.revision = 55
	tab.setValue("/codex")
	// Streaming and activity revisions must not drop command discovery.
	m.receiveCommandCatalog(commandCatalogMsg{
		id: tab.id, client: client, generation: 7,
		commands: []command{{Name: "codex-fast", Description: "Fast mode", Source: "extension"}},
	})
	choices := m.completion(tab)
	if len(choices) != 1 || choices[0].Name != "codex-fast" || choices[0].Description != "Fast mode" {
		t.Fatalf("plugin command missing while busy: %#v", choices)
	}

	// A late response from an old client or cycle must not replace the catalog.
	m.receiveCommandCatalog(commandCatalogMsg{
		id: tab.id, client: other, generation: 7,
		commands: []command{{Name: "stale-client"}},
	})
	m.receiveCommandCatalog(commandCatalogMsg{
		id: tab.id, client: client, generation: 8,
		commands: []command{{Name: "stale-generation"}},
	})
	tab.setValue("/codex")
	if choices = m.completion(tab); len(choices) != 1 || choices[0].Name != "codex-fast" {
		t.Fatalf("stale catalog replaced current commands: %#v", choices)
	}

	// A valid empty list clears commands removed by the backend; transient
	// errors keep the previous snapshot for retry.
	m.receiveCommandCatalog(commandCatalogMsg{
		id: tab.id, client: client, generation: 7, err: errors.New("temporary"),
	})
	if choices = m.completion(tab); len(choices) != 1 || choices[0].Name != "codex-fast" {
		t.Fatalf("transient error cleared commands: %#v", choices)
	}
	m.receiveCommandCatalog(commandCatalogMsg{
		id: tab.id, client: client, generation: 7, commands: []command{},
	})
	tab.setValue("/codex")
	if choices = m.completion(tab); len(choices) != 0 {
		t.Fatalf("empty catalog retained stale commands: %#v", choices)
	}
}

func TestCommandCatalogFetchCoalescesRequests(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, _ := fakeClient(t)
	tab.client = client
	tab.cycle = sessionCycle{phase: cycleActive, generation: 1}
	tab.setValue("/fixture-pl")
	cmd := m.ensureSlashCommandCatalog(tab, false)
	if cmd == nil || m.ensureSlashCommandCatalog(tab, false) != nil {
		t.Fatal("expected exactly one command catalog request")
	}
	msg := cmd().(commandCatalogMsg)
	if msg.err != nil || len(msg.commands) < 2 {
		t.Fatalf("catalog fetch failed: %+v", msg)
	}
	m.Update(msg)
	choices := m.completion(tab)
	if len(choices) != 1 || choices[0].Name != "fixture-plugin" || choices[0].Source != "extension" {
		t.Fatalf("extension command not available for completion: %#v", choices)
	}

	tab.setValue("/")
	if m.ensureSlashCommandCatalog(tab, false) != nil {
		t.Fatal("repeated input ignored the catalog cache")
	}
	m.cycleClosed(cycleClosedMsg{id: tab.id, client: client, generation: 1})
	if len(tab.commands) != 0 {
		t.Fatal("closed backend left stale completions")
	}
}

func TestColdSlashDiscoveryIncludesAmbiguousPrefixes(t *testing.T) {
	for _, value := range []string{"/", "/co", "/pt"} {
		t.Run(value, func(t *testing.T) {
			m := testModel(t, "")
			tab := m.current()
			tab.setValue(value)
			if cmd := m.ensureSlashCommandCatalog(tab, false); cmd == nil || tab.cycle.phase != cycleIdle {
				t.Fatal("ambiguous prefix should briefly wait for local input")
			}
			m.Update(commandDiscoveryMsg{id: tab.id, draftRevision: tab.draftRevision})
			if tab.cycle.phase != cycleStarting || tab.cycle.intent != nil || tab.resume.submit != nil {
				t.Fatal("paused slash did not start discovery without sending a prompt")
			}
		})
	}
}

func TestColdSlashDiscoveryDoesNotOutliveInput(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.setValue("/")
	stale := commandDiscoveryMsg{id: tab.id, draftRevision: tab.draftRevision}
	tab.setValue("/res")
	m.Update(stale)
	tab.setValue("/resume")
	if cmd := m.ensureSlashCommandCatalog(tab, false); cmd != nil || tab.cycle.phase != cycleIdle {
		t.Fatal("local slash query started a backend")
	}
	tab.setValue("/co")
	waiting := commandDiscoveryMsg{id: tab.id, draftRevision: tab.draftRevision}
	m.completionHidden = true
	m.Update(waiting)
	m.completionHidden = false
	m.addTab("")
	m.Update(waiting)
	if tab.cycle.phase != cycleIdle || m.current().cycle.phase != cycleIdle {
		t.Fatal("dismissed or background query started a backend")
	}
}

func TestCommandArrivalPreservesMenuSelection(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.client, _ = fakeClient(t)
	tab.cycle.phase = cycleActive
	tab.setValue("/co")
	m.key(tea.KeyPressMsg{Code: tea.KeyDown})
	selected := m.completion(tab)[m.completionIndex].Name
	m.Update(commandCatalogMsg{id: tab.id, client: tab.client, commands: []command{{Name: "co", Source: "extension"}}})
	m.key(tea.KeyPressMsg{Code: tea.KeyTab})
	assertValue(t, tab, "/"+selected+" ")
}

func TestLargeSlashCatalogCanScrollToAllExtensions(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	for i := range 80 {
		tab.commands = append(tab.commands, command{Name: fmt.Sprintf("skill:test-%d", i), Source: "skill"})
	}
	tab.commands = append(tab.commands, command{Name: "z-plugin", Source: "extension"})
	tab.setValue("/")
	m.key(tea.KeyPressMsg{Code: tea.KeyUp})
	m.key(tea.KeyPressMsg{Code: tea.KeyTab})
	assertValue(t, tab, "/z-plugin ")
}

func TestSubmissionDuringCatalogStartupIsDeferredNotRejected(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.setValue("/fixture-plugin")
	if cmd := m.ensureSlashCommandCatalog(tab, false); cmd == nil || tab.cycle.phase != cycleStarting {
		t.Fatal("catalog startup was not scheduled")
	}
	tab.setValue("actual prompt")
	cmd := m.submit(tab, false)
	if cmd != nil || tab.resume.submit == nil || tab.editor.Value() != "" {
		t.Fatal("submission during catalog startup was not captured")
	}
	if tab.resume.submit.original != "actual prompt" || len(tab.dialogs) != 0 {
		t.Fatalf("wrong deferred submission: %+v", tab.resume.submit)
	}
	// A second explicit submit while one is already captured remains guarded.
	tab.setValue("later")
	m.submit(tab, false)
	assertValue(t, tab, "later")
}

func TestCatalogStartupPreservesLocalDispatch(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	m.beginCycle(tab, nil)
	m.submit(tab, false)
	if tab.resume.submit != nil {
		t.Fatal("empty submission queued a prompt")
	}
	tab.setValue("/hotkeys")
	m.submit(tab, false)
	if tab.resume.submit != nil || len(tab.dialogs) != 1 || tab.dialogs[0].kind != "help" {
		t.Fatal("local command was forwarded as a prompt")
	}
	tab.dialogs = nil
	tab.setValue("/model")
	m.submit(tab, false)
	if tab.cycle.intent == nil || tab.resume.submit != nil || tab.cycle.generation != 1 {
		t.Fatal("model picker did not join the catalog startup")
	}
	client, wire := fakeClient(t)
	m.cycleOpened(openedMsg{id: tab.id, generation: 1, client: client})
	tab.resume.pending = false
	reply := m.runCycleIntent(tab)().(replyMsg)
	if reply.op != "get_available_models" || wireRecords(t, wire, 1)[0]["type"] != "get_available_models" || m.runCycleIntent(tab) != nil {
		t.Fatal("local backend operation did not execute exactly once")
	}
}

func TestCatalogCompletionKeepsLocalCommandPrecedence(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	tab.client, _ = fakeClient(t)
	tab.cycle = sessionCycle{phase: cycleActive, generation: 1}
	tab.commands = []command{{Name: "new", Description: "extension duplicate", Source: "extension"}, {Name: "plugin-only", Source: "extension"}}
	tab.setValue("/new")
	choices := m.completion(tab)
	if len(choices) != 1 || choices[0].Description == "extension duplicate" {
		t.Fatalf("local precedence broken: %#v", choices)
	}
	tab.setValue("/plugin with arguments")
	// Insert mode default Enter executes completion rather than inserting a newline.
	reply := commandResult(m.key(tea.KeyPressMsg{Code: tea.KeyEnter})).(replyMsg)
	if reply.op != "prompt" || reply.text != "/plugin-only with arguments" {
		t.Fatalf("extension completion did not execute: %+v", reply)
	}
}
