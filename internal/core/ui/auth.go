package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	rpc "pi-goui/internal/runtime"
)

type authDoneMsg struct {
	id                       int
	action, provider, output string
	err                      error
}

func parseAuthLoginArgs(raw string) (provider string, flags []string, err error) {
	for _, field := range strings.Fields(raw) {
		switch field {
		case "--api-key", "--no-browser":
			flags = append(flags, field)
		default:
			if strings.HasPrefix(field, "-") {
				return "", nil, fmt.Errorf("不支持的参数：%s", field)
			}
			if provider != "" {
				return "", nil, fmt.Errorf("只能指定一个服务商：%s %s", provider, field)
			}
			provider = field
		}
	}
	return provider, flags, nil
}

func (m *Model) authBusyReason(t *tab) string {
	if t == nil {
		return "会话不可用"
	}
	if t.state.Busy || t.state.Compacting || t.sending || t.awaitingStart || t.resume.submit != nil || t.cycle.phase == cycleStarting || t.cycle.phase == cycleClosing {
		return "当前会话尚未空闲，请等待任务完成或中止后再管理登录。"
	}
	return ""
}

func (m *Model) authCommand(t *tab, args ...string) (*exec.Cmd, error) {
	return rpc.Command(m.opts.Bin, m.tabDirectory(t), m.cfg.AgentDir, args...)
}

func (m *Model) runAuthLogin(t *tab, raw string) tea.Cmd {
	if reason := m.authBusyReason(t); reason != "" {
		t.notify(reason)
		return nil
	}
	provider, flags, err := parseAuthLoginArgs(raw)
	if err != nil {
		t.notify(err.Error())
		return nil
	}
	if provider == "" {
		d := m.newDialog("auth-login", "登录 Pi 账号", "输入服务商 ID，例如 openai-codex、github-copilot、kimi-coding、zai；可附加 --api-key 或 --no-browser。")
		d.editor.Area.Placeholder = "openai-codex"
		t.dialogs = append(t.dialogs, d)
		return m.focus(t)
	}
	args := append([]string{"auth", "login", provider}, flags...)
	cmd, err := m.authCommand(t, args...)
	if err != nil {
		t.notify(err.Error())
		return nil
	}
	id := t.id
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return authDoneMsg{id: id, action: "login", provider: provider, err: err}
	})
}

func storedAuthProviders(agentDir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(agentDir, "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, err
	}
	providers := make([]string, 0, len(stored))
	for provider := range stored {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	return providers, nil
}

func (m *Model) runAuthLogout(t *tab, raw string) tea.Cmd {
	if reason := m.authBusyReason(t); reason != "" {
		t.notify(reason)
		return nil
	}
	provider := strings.TrimSpace(raw)
	if provider == "" {
		providers, err := storedAuthProviders(m.cfg.AgentDir)
		if err != nil {
			t.notify("读取凭据失败：" + err.Error())
			return nil
		}
		if len(providers) == 0 {
			t.notify("没有已保存的登录凭据；环境变量中的 API Key 无需 /logout。")
			return nil
		}
		d := m.newDialog("auth-logout", "退出登录", "选择要移除本地凭据的服务商")
		for _, p := range providers {
			d.options = append(d.options, option{Label: p, Value: p})
		}
		t.dialogs = append(t.dialogs, d)
		return m.focus(t)
	}
	if strings.HasPrefix(provider, "-") || strings.ContainsAny(provider, " \t\r\n") {
		t.notify("用法：/logout <provider>")
		return nil
	}
	cmd, err := m.authCommand(t, "auth", "logout", provider)
	if err != nil {
		t.notify(err.Error())
		return nil
	}
	id := t.id
	return func() tea.Msg {
		out, err := cmd.CombinedOutput()
		return authDoneMsg{id: id, action: "logout", provider: provider, output: strings.TrimSpace(string(out)), err: err}
	}
}

func (m *Model) authFinished(v authDoneMsg) tea.Cmd {
	t := m.byID(v.id)
	if t == nil {
		return nil
	}
	if v.err != nil {
		detail := strings.TrimSpace(v.output)
		if detail == "" {
			detail = v.err.Error()
		}
		if v.action == "login" {
			t.notify("登录失败：" + detail)
		} else {
			t.notify("退出登录失败：" + detail)
		}
		return nil
	}
	message := "登录成功，正在重启当前会话的 Pi"
	if v.action == "logout" {
		message = "已退出登录：" + v.provider
	}
	return m.restartForAuth(t, message)
}

func (m *Model) restartForAuth(origin *tab, message string) tea.Cmd {
	var cmds []tea.Cmd
	restartedOrigin := false
	for _, t := range m.tabs {
		if t == nil || t.client == nil || t.dead || t.cycle.phase != cycleActive || t.cycle.restarting {
			continue
		}
		if t.state.Busy || t.state.Compacting || t.sending || t.awaitingStart || t.resume.submit != nil {
			continue
		}
		t.cycle.restarting = true
		t.cycle.restartNotice = message
		if t == origin {
			restartedOrigin = true
		}
		cmds = append(cmds, m.closeCycle(t))
	}
	if len(cmds) == 0 {
		if origin != nil {
			origin.notify(strings.TrimSuffix(message, "，正在重启当前会话的 Pi"))
		}
		return nil
	}
	if !restartedOrigin && origin != nil {
		origin.notify("登录凭据已更新；其他会话仍在运行，完成后可重新打开。")
	}
	return tea.Batch(cmds...)
}
