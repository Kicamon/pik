package input

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// CopyText writes the desktop clipboard without relying on the terminal's
// OSC 52 permissions. Run helpers only inside the command, never in Update.
// In SSH sessions the target is the user's terminal, not the remote desktop.
func CopyText(text string) tea.Cmd {
	return func() tea.Msg {
		if os.Getenv("SSH_CONNECTION") == "" && os.Getenv("SSH_TTY") == "" && copyLocal(text) {
			return nil
		}
		return tea.SetClipboard(text)()
	}
}

func copyLocal(text string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	write := func(name string, args ...string) bool {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdin = strings.NewReader(text)
		// Clipboard owners can fork to serve future paste requests. Don't
		// capture their stdout/stderr or wait on an inherited output pipe.
		cmd.WaitDelay = 200 * time.Millisecond
		return cmd.Run() == nil
	}
	if runtime.GOOS == "darwin" {
		return write("pbcopy")
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" && write("wl-copy", "--type", "text/plain;charset=utf-8") {
		return true
	}
	if os.Getenv("DISPLAY") != "" {
		return write("xclip", "-selection", "clipboard", "-in") || write("xsel", "--clipboard", "--input")
	}
	return false
}
