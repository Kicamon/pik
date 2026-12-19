package ui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	rpc "pi-goui/internal/runtime"
)

// Commands belong to the backend, not to a particular transcript revision.
type commandCatalogState struct {
	pending      bool
	refreshAfter time.Time
}

type commandCatalogMsg struct {
	id         int
	client     *rpc.Client
	generation uint64
	commands   []command
	err        error
}

type commandDiscoveryMsg struct {
	id                        int
	generation, draftRevision uint64
}

func parseCommandCatalog(raw json.RawMessage) ([]command, error) {
	var payload struct {
		Commands []command `json:"commands"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Commands == nil {
		return nil, errors.New("missing Pi command list")
	}
	out := make([]command, 0, len(payload.Commands))
	seen := make(map[string]bool, len(payload.Commands))
	for _, item := range payload.Commands {
		item.Name = strings.TrimPrefix(strings.TrimSpace(item.Name), "/")
		if item.Name == "" || seen[item.Name] || strings.IndexFunc(item.Name, unicode.IsSpace) >= 0 {
			continue
		}
		item.Description = strings.TrimSpace(item.Description)
		item.Source = strings.TrimSpace(item.Source)
		seen[item.Name] = true
		out = append(out, item)
	}
	return out, nil
}

func (m *Model) refreshCommandCatalog(t *tab) tea.Cmd {
	if t.client == nil || t.dead || t.cycle.phase != cycleActive || t.commandCatalog.pending || time.Now().Before(t.commandCatalog.refreshAfter) {
		return nil
	}
	t.commandCatalog.pending = true
	msg := commandCatalogMsg{id: t.id, client: t.client, generation: t.cycle.generation}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		raw, err := msg.client.Call(ctx, map[string]any{"type": "get_commands"})
		if err != nil {
			msg.err = err
		} else {
			msg.commands, msg.err = parseCommandCatalog(raw)
		}
		return msg
	}
}

func (m *Model) receiveCommandCatalog(v commandCatalogMsg) {
	t := m.byID(v.id)
	if t == nil || t.client != v.client || t.cycle.generation != v.generation || t.cycle.phase != cycleActive || t.dead {
		return
	}
	t.commandCatalog.pending = false
	if v.err != nil {
		// Keep the last good list on a transient failure; retry on later input.
		t.commandCatalog.refreshAfter = time.Now().Add(time.Second)
		return
	}
	t.commandCatalog.refreshAfter = time.Now().Add(5 * time.Second)
	if t != m.current() || !strings.HasPrefix(t.editor.Value(), "/") {
		t.commands = v.commands
		return
	}
	// Once the user has navigated the menu, inserting a plugin above their
	// selection must not change which command Enter will run.
	var selected string
	if m.completionIndex > 0 {
		if old := m.completion(t); m.completionIndex < len(old) {
			selected = old[m.completionIndex].Name
		}
	}
	t.commands = v.commands
	m.completionIndex = 0
	if selected != "" {
		for i, c := range m.completion(t) {
			if c.Name == selected {
				m.completionIndex = i
				break
			}
		}
	}
	m.clampScroll(t)
}

func (m *Model) ensureSlashCommandCatalog(t *tab, waited bool) tea.Cmd {
	if t == nil || t.pane != draftPane || m.completionHidden || m.searching != "" || t.readOnly() || len(t.dialogs) > 0 || !t.editor.CanComplete() {
		return nil
	}
	value := t.editor.Value()
	query, _, ok := slashParts(value)
	if !ok {
		return nil
	}
	if _, file := mentionAt(value, t.editor.CursorOffset()); file {
		return nil
	}
	if t.client != nil {
		return m.refreshCommandCatalog(t)
	}
	if t.cycle.phase != cycleIdle || t.cycle.intent != nil || t.resume.pending || t.resume.submit != nil || t.resume.failed || t.forkPending || t.mutation != nil {
		return nil
	}
	// A bare slash or a short prefix such as /co can match both local and
	// extension commands. Give quick local commands time to finish without
	// acquiring a writer, but never exclude plugins based on a fuzzy match.
	localMatch := false
	for _, c := range localCommands {
		if query == c.Name {
			return nil
		}
		if _, match := fuzzyScore(c.Name, query); match {
			localMatch = true
		}
	}
	if localMatch && !waited {
		v := commandDiscoveryMsg{id: t.id, generation: t.cycle.generation, draftRevision: t.draftRevision}
		return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return v })
	}
	return m.beginCycle(t, nil)
}
