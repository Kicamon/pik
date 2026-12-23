package ui

import (
	"context"
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/input"
)

type inputMethodState struct {
	normal bool
	cancel context.CancelFunc
}

type inputMethodDone struct{}

// Run at most one switch at a time. If the user changes modes or tabs while
// fcitx is busy, the completion message schedules only the latest state.
func (m *Model) syncInputMethod() tea.Cmd {
	t := m.current()
	bin := m.opts.Fcitx5Remote
	im := &m.inputMethod
	if bin == "" || t == nil || im.cancel != nil {
		return nil
	}
	normal := t.editor.Vi.Mode != input.Insert && t.editor.Vi.Mode != input.Replace
	if t.pane != draftPane {
		normal = len(t.dialogs) == 0 || t.dialogs[0].preview != nil
	}
	if m.inspectorFullscreen() && len(t.dialogs) == 0 {
		normal = true
	}
	if m.searching != "" {
		normal = false
	}
	if im.normal == normal {
		return nil
	}
	arg := "-o"
	if normal {
		arg = "-c"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	im.normal, im.cancel = normal, cancel
	return func() tea.Msg {
		defer cancel()
		// An absent or unresponsive daemon must never block editing.
		_ = exec.CommandContext(ctx, bin, arg).Run()
		return inputMethodDone{}
	}
}
