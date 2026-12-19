package ui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"pi-goui/internal/core/render"
)

// Only enumerate expanded directories. Neither opening the sidebar nor moving
// the cursor reads file bodies, and a directory symlink is never an expander.
func scanTree(ctx context.Context, cwd string, expanded map[string]bool) ([]render.FileTreeRow, string, error) {
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	var rows []render.FileTreeRow
	var notice string
	remaining := fileCompletionLimit
	var walk func(string) error
	walk = func(dir string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := root.Open(dir)
		if err != nil {
			return err
		}
		items, err := f.ReadDir(remaining + 1)
		f.Close()
		if err != nil && err != io.EOF {
			return err
		}
		if len(items) > remaining {
			notice = "条目过多，仅显示部分文件"
			items = items[:remaining]
		}
		remaining -= len(items)
		sort.Slice(items, func(i, j int) bool {
			if items[i].IsDir() != items[j].IsDir() {
				return items[i].IsDir()
			}
			return items[i].Name() < items[j].Name()
		})
		for _, item := range items {
			name := item.Name()
			if (!item.IsDir() && !item.Type().IsRegular()) || !allowedFileName(name) || !utf8.ValidString(name) || render.Clean(name) != name {
				continue
			}
			rel := path.Join(dir, name)
			open := item.IsDir() && expanded[rel]
			rows = append(rows, render.FileTreeRow{Path: rel, Dir: item.IsDir(), Expanded: open})
			if open {
				if err := walk(rel); err != nil {
					notice = "部分目录无法读取 · r 刷新"
				}
			}
		}
		return ctx.Err()
	}
	if err := walk("."); err != nil {
		return nil, "", err
	}
	if len(rows) == 0 {
		return nil, notice, nil
	}
	prefix, _, err := gitQuery(ctx, cwd, "rev-parse", "--show-prefix")
	if err != nil {
		return rows, notice, nil // Ordinary directory, or Git is not installed.
	}
	var names bytes.Buffer
	for _, row := range rows {
		names.WriteString("./") // A leading colon in a filename is not pathspec magic.
		names.WriteString(row.Path)
		names.WriteByte(0)
	}
	// check-ignore accepts names relative to cwd and exits 1 for no matches.
	ignored, cut, err := gitQueryInput(ctx, cwd, names.Bytes(), "check-ignore", "-z", "--stdin")
	var exit *exec.ExitError
	if cut || err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, "", errors.New("无法检查 Git 忽略规则")
	}
	hidden := make(map[string]bool)
	for name := range strings.SplitSeq(string(ignored), "\x00") {
		hidden[strings.TrimPrefix(name, "./")] = true
	}
	// Porcelain paths are repository-relative even for a nested workspace.
	changes, cut, err := gitQuery(ctx, cwd, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--", ".")
	if cut || err != nil {
		notice = "Git 状态不完整 · r 刷新"
	}
	marks := treeGitMarks(changes, strings.TrimSuffix(string(prefix), "\n"))
	visible := rows[:0]
	for _, row := range rows {
		if !hidden[row.Path] {
			row.Git = marks[row.Path]
			visible = append(visible, row)
		}
	}
	return visible, notice, nil
}

func treeGitMarks(data []byte, prefix string) map[string]string {
	marks := make(map[string]string)
	for {
		record, rest, ok := bytes.Cut(data, []byte{0})
		if !ok {
			return marks
		}
		data = rest
		if len(record) < 4 || record[2] != ' ' {
			continue
		}
		name, ok := strings.CutPrefix(string(record[3:]), prefix)
		if !ok || name == "" {
			continue
		}
		status := strings.TrimSpace(string(record[:2]))
		if status == "" {
			continue
		}
		mark := status[len(status)-1:]
		if strings.Contains(status, "U") || status == "AA" || status == "DD" {
			mark = "!"
		}
		marks[name] = mark
		for dir := path.Dir(name); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if marks[dir] != "" {
				break
			}
			marks[dir] = "•"
		}
	}
}

func readTreePreview(cwd, name string) string {
	const limit = 32 << 10
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return "工作目录不可用"
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return "文件不存在或不是普通文件"
	}
	f, err := root.Open(name)
	if err != nil {
		return "无法打开文件"
	}
	defer f.Close()
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		return "文件已变更，请刷新后重试"
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return "无法读取文件"
	}
	if len(data) == 0 {
		return "（空文件）"
	}
	more := len(data) > limit
	if more {
		end := limit
		for end > limit-utf8.UTFMax+1 && !utf8.RuneStart(data[end]) {
			end--
		}
		data = data[:end]
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "二进制或非 UTF-8 文件，不显示内容"
	}
	text := render.Clean(strings.ReplaceAll(string(data), "\t", "    "))
	if more {
		text += "\n… 仅预览前 32 KiB"
	}
	return text
}
