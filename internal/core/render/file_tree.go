package render

import (
	"fmt"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/config"
	frames "pi-goui/internal/core/render/frame"
)

// The switch shares the current heading row, keeping session hit targets fixed.
func SidebarSwitch(files bool, key string, inner int) (label string, start int) {
	label = "文件树"
	if files {
		label = "会话"
	}
	if key != "" && key != "未绑定" {
		if s := label + " " + oneLine(key); ansi.StringWidth(s)+9 <= inner {
			label = s
		}
	}
	if ansi.StringWidth(label)+9 > inner {
		return "", inner
	}
	return label, inner - ansi.StringWidth(label)
}

func sidebarHeading(files bool, key string, inner int, theme config.Theme) string {
	title := "会话统计"
	if files {
		title = "文件树"
	}
	label, start := SidebarSwitch(files, key, inner)
	return lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Text)).Bold(true).Render(title) +
		strings.Repeat(" ", max(0, start-ansi.StringWidth(title))) + paint(label, theme.Accent)
}

const FileTreeStart = 4

func FileTreeCapacity(height int) int { return max(1, height-FileTreeStart-3) }

type FileTreeRow struct {
	Path, Git     string // slash-separated path relative to this tab's cwd
	Dir, Expanded bool
}

type FileTreeView struct {
	Directory, Key, Notice    string
	Rows                      []FileTreeRow
	Offset, Selected, Hovered int
	Focused                   bool
}

func FileSidebar(v FileTreeView, theme config.Theme, width, height int) string {
	inner := max(0, width-4)
	rule := paint(strings.Repeat("─", inner), theme.Border)
	count := fmt.Sprintf("%d/%d", min(len(v.Rows), v.Selected+1), len(v.Rows))
	root := fit(oneLine(filepath.Base(v.Directory))+"/", max(0, inner-len(count)-1))
	body := []string{
		sidebarHeading(true, v.Key, inner, theme),
		sidebarPair(root, count, inner, theme), rule,
	}
	for i := v.Offset; i < v.Offset+FileTreeCapacity(height); i++ {
		line := ""
		if i < len(v.Rows) {
			line = fileTreeLine(v.Rows[i], inner, theme, i == v.Selected, i == v.Hovered, v.Focused)
		} else if i == 0 {
			label := v.Notice
			if label == "" {
				label = "此目录没有可显示的文件"
			}
			line = paint(label, theme.Muted)
		}
		body = append(body, line)
	}
	hint := "↵ 打开  a 引用  i 输入"
	if inner < ansi.StringWidth(hint) {
		hint = "a 引用  i 输入"
	}
	if !v.Focused {
		hint = "点击文件树继续浏览"
	}
	if v.Notice != "" && len(v.Rows) > 0 {
		hint = v.Notice
	}
	body = append(body, rule, paint(fit(hint, inner), theme.Muted))
	return strings.Join(frames.Box("sidebar", body, width, theme), "\n")
}

func fileTreeLine(row FileTreeRow, width int, theme config.Theme, selected, hovered, focused bool) string {
	depth := min(strings.Count(row.Path, "/"), max(0, (width-12)/2))
	name := Clean(filepath.Base(row.Path))
	mark, color := "  ", theme.Text
	if row.Dir {
		name += "/"
		mark, color = "▸ ", theme.Accent
		if row.Expanded {
			mark = "▾ "
		}
	}
	prefix := "  "
	if selected {
		prefix = "› "
	}
	if hovered {
		color = theme.Accent
	}
	guide := strings.Repeat("│ ", depth)
	label := mark + name
	cells := width - ansi.StringWidth(guide) - 2
	if row.Git != "" {
		cells -= 2
	}
	label = fit(label, cells)
	git := ""
	if row.Git != "" {
		git = strings.Repeat(" ", max(1, cells+1-ansi.StringWidth(label))) + row.Git
	}
	if selected && focused {
		bg := theme.Selection
		if bg == "" {
			bg = theme.UserBackground
		}
		return lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color(theme.Text)).
			Bold(true).Width(width).Render(prefix + guide + label + git)
	}
	status := theme.Warning
	switch row.Git {
	case "?", "A":
		status = theme.Success
	case "!", "D":
		status = theme.Error
	}
	return paint(prefix, theme.Accent) + paint(guide, theme.Dim) + paint(label, color) + paint(git, status)
}
