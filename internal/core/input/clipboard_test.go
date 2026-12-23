package input

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestClipboardYankRegisters(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "fixture")
	for _, tc := range []struct {
		keys, want string
	}{
		{"ggYY", "你好 world\n"},
		{"gg2Yy", "你好 world\n第二行\n"},
		{"ggYiw", "你好"},
		{"ggwY$", "world"},
		{"ggvlY", "你好"},
		{"ggVjY", "你好 world\n第二行\n"},
		{"gg\x16jlY", "你好\n第二"},
		{`ggw"+yiw`, "world"},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			e := viEditor("你好 world\n第二行")
			viKeys(e, tc.keys[:len(tc.keys)-1])
			cmd := e.ViKey(tc.keys[len(tc.keys)-1:])
			if cmd == nil || fmt.Sprint(cmd()) != tc.want {
				t.Fatalf("expected OSC 52 fallback with %q", tc.want)
			}
			for _, name := range []string{"", "+"} {
				r, ok := e.Vi.register(name)
				if !ok || r.text+lineEnding(r.lines) != tc.want {
					t.Fatalf("wrong register %q: %+v", name, r)
				}
			}
		})
	}
}

func TestClipboardLocalAndFallback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux clipboard helpers")
	}
	dir := t.TempDir()
	capture := filepath.Join(dir, "result")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("PATH", dir)
	t.Setenv("CAPTURE", capture)
	t.Setenv("WAYLAND_DISPLAY", "fixture")
	t.Setenv("DISPLAY", ":fixture")
	helper := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const save = `printf '%s\n' "$*" >"$CAPTURE"
exec /bin/cat >>"$CAPTURE"`
	helper("wl-copy", save)
	helper("xclip", save)
	const value = "中文 '单引号' $HOME\n  second line\n"
	check := func(args string) {
		t.Helper()
		if msg := CopyText(value)(); msg != nil {
			t.Fatalf("local clipboard unnecessarily fell back: %T", msg)
		}
		b, err := os.ReadFile(capture)
		if err != nil || string(b) != args+"\n"+value {
			t.Fatalf("clipboard helper: %q (%v)", b, err)
		}
	}
	check("--type text/plain;charset=utf-8")
	helper("wl-copy", "exit 1")
	check("-selection clipboard -in")
	helper("xclip", "exit 1")
	helper("xsel", save)
	check("--clipboard --input")
	helper("xsel", "exit 1")
	if msg := CopyText(value)(); fmt.Sprint(msg) != value {
		t.Fatal("failed providers did not fall back to OSC 52")
	}
	helper("wl-copy", save)
	t.Setenv("SSH_CONNECTION", "fixture")
	if msg := CopyText(value)(); fmt.Sprint(msg) != value {
		t.Fatal("SSH session wrote to the remote desktop")
	}
}
