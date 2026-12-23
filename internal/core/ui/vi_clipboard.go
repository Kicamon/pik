package ui

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"pi-goui/internal/core/input"
	"pi-goui/internal/core/render"
)

// A clipboard helper may finish after the user switched tabs or typed more.
// Only apply a result to the original, unchanged selection on the UI thread.
type viPutRequest struct {
	tab      *tab
	revision uint64
	put      input.ClipboardPut
	deadline time.Time
}
type viPutResult struct {
	request *viPutRequest
	text    string
	ok      bool
}

// OSC 52 replies have no request ID. Drain an outstanding reply even
// after cancellation, without handing it to the next tab or image paste.
func (m *Model) cancelViPut() {
	if m.viPut != nil && !m.viPut.deadline.IsZero() {
		m.viPut.tab = nil
	} else {
		m.viPut = nil
	}
}

func (m *Model) requestViPut(t *tab, put input.ClipboardPut) tea.Cmd {
	if m.viPut != nil {
		t.notify("剪贴板读取中")
		return nil
	}
	req := &viPutRequest{tab: t, revision: t.draftRevision, put: put}
	m.viPut = req
	return func() tea.Msg {
		text, ok := localClipboardText()
		return viPutResult{req, text, ok}
	}
}

func (m *Model) finishViPut(r viPutResult) tea.Cmd {
	if r.request != m.viPut || m.viPut == nil {
		return nil
	}
	m.viPut = nil
	t := r.request.tab
	if t == nil || t != m.current() || m.inspectorFullscreen() || t.draftRevision != r.request.revision || t.pane != draftPane || len(t.dialogs) > 0 || t.readOnly() {
		return nil
	}
	if !r.ok && !t.editor.Vi.CachedClipboard(r.request.put) {
		if m.clipboardTarget != nil {
			return nil
		}
		m.viPut = r.request
		m.viPut.deadline = time.Now().Add(2 * time.Second)
		return tea.ReadClipboard
	}
	if blocked, cmd := m.gateSession(t); blocked {
		return cmd
	}
	before := t.editor.Value()
	t.editor.ApplyClipboardPut(r.request.put, render.Clean(strings.ReplaceAll(r.text, "\r\n", "\n")), r.ok)
	m.draftEdited(t, before)
	m.resizeEditor(t)
	return nil
}

func localClipboardText() (string, bool) {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	read := func(name string, args ...string) (string, bool) {
		cmd := exec.CommandContext(ctx, name, args...)
		pipe, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return "", false
		}
		const limit = 4 << 20
		data, err := io.ReadAll(io.LimitReader(pipe, limit+1))
		if len(data) > limit {
			cancel()
		}
		if cmd.Wait() != nil || err != nil || len(data) > limit || !utf8.Valid(data) {
			return "", false
		}
		return string(data), true
	}
	if runtime.GOOS == "darwin" {
		return read("pbpaste")
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if text, ok := read("wl-paste", "--no-newline", "--type", "text"); ok {
			return text, true
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if text, ok := read("xclip", "-selection", "clipboard", "-out"); ok {
			return text, true
		}
		return read("xsel", "--clipboard", "--output")
	}
	return "", false
}
