package ui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestParseAuthLoginArgs(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		provider string
		flags    []string
	}{
		{"", "", nil},
		{"openai-codex", "openai-codex", nil},
		{"openai-codex --no-browser --api-key", "openai-codex", []string{"--no-browser", "--api-key"}},
		{"--api-key zai", "zai", []string{"--api-key"}},
	} {
		provider, flags, err := parseAuthLoginArgs(tc.raw)
		if err != nil || provider != tc.provider || !reflect.DeepEqual(flags, tc.flags) {
			t.Fatalf("parseAuthLoginArgs(%q) = %q, %v, %v", tc.raw, provider, flags, err)
		}
	}
	for _, raw := range []string{"--unknown openai", "openai zai"} {
		if _, _, err := parseAuthLoginArgs(raw); err == nil {
			t.Fatalf("invalid login args accepted: %q", raw)
		}
	}
}

func TestLoginDialogRunsPiAuthLogin(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	bin := filepath.Join(t.TempDir(), "fake-pi")
	writeExecutable(t, bin, "#!/bin/sh\nexit 0\n")
	m.opts.Bin = bin

	_, handled := m.slash(tab, "/login")
	if !handled || len(tab.dialogs) != 1 || tab.dialogs[0].kind != "auth-login" {
		t.Fatalf("login dialog not opened: handled=%v dialogs=%d", handled, len(tab.dialogs))
	}
	tab.dialogs[0].editor.SetValue("openai-codex --no-browser")
	if cmd := m.dialogKey(tab, tea.KeyPressMsg{Code: tea.KeyEnter}, "enter"); cmd == nil {
		t.Fatal("login confirmation did not start pi auth login")
	}
	if len(tab.dialogs) != 0 {
		t.Fatal("login confirmation left the prompt dialog open")
	}
}

func TestLogoutDialogListsStoredProviders(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	if err := os.WriteFile(filepath.Join(m.cfg.AgentDir, "auth.json"), []byte(`{"openai-codex":{"type":"oauth"},"deepseek":{"type":"api_key"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	_, handled := m.slash(tab, "/logout")
	if !handled || len(tab.dialogs) != 1 || tab.dialogs[0].kind != "auth-logout" {
		t.Fatal("logout did not open a stored-provider picker")
	}
	options := m.filtered(tab.dialogs[0])
	if len(options) != 2 || options[0].Value != "deepseek" || options[1].Value != "openai-codex" {
		t.Fatalf("stored providers not sorted in picker: %#v", options)
	}
}

func TestLogoutUsesPiBinaryAndAgentDir(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	argsFile := filepath.Join(t.TempDir(), "args")
	agentFile := filepath.Join(t.TempDir(), "agent")
	t.Setenv("AUTH_ARGS_FILE", argsFile)
	t.Setenv("AUTH_AGENT_FILE", agentFile)
	bin := filepath.Join(t.TempDir(), "fake-pi")
	writeExecutable(t, bin, "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$AUTH_ARGS_FILE\"\nprintf '%s\\n' \"$PI_CODING_AGENT_DIR\" > \"$AUTH_AGENT_FILE\"\nprintf 'Logged out\\n'\n")
	m.opts.Bin = bin

	cmd := m.runAuthLogout(tab, "zai")
	if cmd == nil {
		t.Fatal("logout command missing")
	}
	msg, ok := cmd().(authDoneMsg)
	if !ok || msg.err != nil || msg.output != "Logged out" || msg.action != "logout" || msg.provider != "zai" {
		t.Fatalf("unexpected logout result: %+v", msg)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSpace(string(raw)), "\n"); !reflect.DeepEqual(got, []string{"auth", "logout", "zai"}) {
		t.Fatalf("pi args = %q", got)
	}
	raw, err = os.ReadFile(agentFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(raw)); got != m.cfg.AgentDir {
		t.Fatalf("PI_CODING_AGENT_DIR = %q, want %q", got, m.cfg.AgentDir)
	}
}

func TestAuthSuccessRestartsIdleBackend(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, _ := fakeClient(t)
	tab.client = client
	tab.cycle.phase = cycleActive
	tab.cycle.generation = 1

	cmd := m.authFinished(authDoneMsg{id: tab.id, action: "login", provider: "openai-codex"})
	if cmd == nil || !tab.cycle.restarting || tab.cycle.phase != cycleClosing || tab.cycle.restartNotice != "登录成功，正在重启当前会话的 Pi" {
		t.Fatalf("auth success did not schedule backend restart: %+v", tab.cycle)
	}
}

func TestAuthFailureOnlyNotifies(t *testing.T) {
	m := testModel(t, "")
	tab := m.current()
	client, _ := fakeClient(t)
	tab.client = client
	tab.cycle.phase = cycleActive
	tab.cycle.generation = 1

	if cmd := m.authFinished(authDoneMsg{id: tab.id, action: "login", err: errors.New("exit status 1")}); cmd != nil {
		t.Fatal("failed login restarted backend")
	}
	if tab.cycle.restarting || !strings.Contains(tab.toast.text, "登录失败") {
		t.Fatalf("failed login lacked notice or restarted: %+v", tab)
	}
}
