package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/cmd/internal/startup"
	"pi-goui/internal/core/config"
	"pi-goui/internal/core/session"
	"pi-goui/internal/core/ui"
	rpc "pi-goui/internal/runtime"
)

func run() error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("pik", flag.ContinueOnError)
	var opts ui.Options
	var check, cont bool
	var recoverFile string
	fs.StringVar(&opts.Cwd, "cwd", cwd, "项目目录")
	fs.StringVar(&opts.Bin, "pi", "", "Pi 可执行文件，默认使用 PI_BIN 或 PATH")
	fs.StringVar(&opts.SessionFile, "session", "", "打开原生 Pi 会话 JSONL 文件")
	fs.StringVar(&recoverFile, "recover-session", "", "校验并打开会话的独立副本，不修改原文件或锁")
	fs.BoolVar(&opts.NoSession, "no-session", false, "临时会话，不保存历史")
	fs.BoolVar(&cont, "continue", false, "恢复当前项目最近的会话")
	fs.BoolVar(&cont, "c", false, "恢复最近的会话")
	fs.BoolVar(&check, "check", false, "检查 RPC 连接，不发送提示词或保存会话")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "用法：pik [选项] [-- 额外的 Pi 参数]")
		fs.PrintDefaults()
	}
	if err = fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	var continueSet bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "continue" || f.Name == "c" {
			continueSet = true
		}
	})
	opts.PiArgs, err = piArgs(fs.Args())
	if err != nil {
		return err
	}
	opts.Cwd, err = filepath.Abs(opts.Cwd)
	if err != nil {
		return err
	}
	st, err := os.Stat(opts.Cwd)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("不是目录：%s", opts.Cwd)
	}
	cfg, err := config.Load(opts.Cwd)
	if err != nil {
		return err
	}
	// Use the same explicit cycle scope in the frontend's reverse-cycle action.
	for i, arg := range opts.PiArgs {
		if arg == "--models" && i+1 < len(opts.PiArgs) {
			var patterns []any
			for _, pattern := range strings.Split(opts.PiArgs[i+1], ",") {
				patterns = append(patterns, strings.TrimSpace(pattern))
			}
			cfg.Settings["enabledModels"] = patterns
		}
	}
	if recoverFile != "" {
		if check || opts.NoSession || opts.SessionFile != "" || cont {
			return fmt.Errorf("--recover-session 不能与 --check、--no-session、--session 或 --continue 同时使用")
		}
		opts.SessionFile, err = session.RecoverCopy(recoverFile)
		if err != nil {
			return fmt.Errorf("无法创建会话恢复副本: %w", err)
		}
		fmt.Fprintf(os.Stderr, "已创建恢复副本：%q（原会话及锁未改动）\n", opts.SessionFile)
	}
	if opts.NoSession && (cont || opts.SessionFile != "") {
		return fmt.Errorf("--no-session 不能与 --continue 或 --session 同时使用")
	}
	resume := !check && !opts.NoSession && (cont || (!continueSet && cfg.ResumeLastSession))
	opts.SessionFile, err = startup.SessionFile(cfg.AgentDir, opts.Cwd, opts.SessionFile, resume)
	if err != nil {
		return err
	}
	if opts.SessionFile != "" {
		opts.SessionFile, err = filepath.Abs(opts.SessionFile)
		if err != nil {
			return err
		}
	}
	if check {
		c, err := rpc.Start(rpc.Config{Bin: opts.Bin, Cwd: opts.Cwd, AgentDir: cfg.AgentDir, NoSession: true, Args: opts.PiArgs})
		if err != nil {
			return err
		}
		defer c.Close()
		// Always consume unsolicited events, even in check mode.
		go func() {
			for range c.Events() {
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		data, err := c.Call(ctx, map[string]any{"type": "get_state"})
		if err != nil {
			return err
		}
		var s session.State
		if err = s.LoadState(data); err != nil {
			return err
		}
		entries, err := c.Call(ctx, map[string]any{"type": "get_entries"})
		if err != nil {
			return err
		}
		if err = s.LoadEntries(entries); err != nil {
			return err
		}
		var raw map[string]any
		_ = json.Unmarshal(data, &raw)
		fmt.Printf("RPC OK · model=%s/%s · thinking=%s · streaming=%v · full-history=yes\n", s.Model.Provider, s.Model.ID, s.Thinking, raw["isStreaming"])
		return nil
	}
	if os.Getenv("PIK_IM_SWITCH") != "0" {
		if path, lookupErr := exec.LookPath("fcitx5-remote"); lookupErr == nil {
			opts.Fcitx5Remote = path
		}
	}
	model := ui.New(opts, cfg)
	defer model.Close()
	defer fmt.Fprint(os.Stdout, ansi.SetPointerShape("default"))
	_, err = tea.NewProgram(model).Run()
	return err
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pik:", err)
		os.Exit(1)
	}
}
