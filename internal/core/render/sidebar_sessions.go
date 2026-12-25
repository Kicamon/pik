package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// SidebarSessionRows is the number of terminal rows occupied by a session card.
const SidebarSessionRows = 2

// SidebarSessionCapacity reports how many complete cards fit in the sidebar.
func SidebarSessionCapacity(height int, contexts ...SidebarContext) int {
	var context SidebarContext
	if len(contexts) > 0 {
		context = contexts[0]
	}
	return SidebarGeometry(height, context).Capacity
}

const (
	workbenchText   = "235;219;178"
	workbenchMuted  = "146;131;116"
	workbenchAccent = "250;189;47"
)

// workbenchStyle resets only the attributes it changes; never paint a background.
func workbenchStyle(text, color string, bold bool) string {
	if text == "" {
		return ""
	}
	start, end := "", ""
	if bold {
		start, end = "\x1b[1m", "\x1b[22m"
	}
	return start + "\x1b[38;2;" + color + "m" + text + "\x1b[39m" + end
}

// ScrollbarMark shares the muted palette between RECENTS and the transcript.
func ScrollbarMark(mark string) string { return workbenchStyle(mark, workbenchMuted, false) }

// SessionSectionTitle and NewSessionLabel use the workbench palette.
func SessionSectionTitle() string { return workbenchStyle("打开的会话", workbenchText, true) }
func NewSessionLabel() string     { return workbenchStyle("+ 新建会话", workbenchAccent, false) }

// SidebarNewButton makes the entire inner row clickable, including padding.
func SidebarNewButton(width int) (start, length int) {
	return 0, max(0, width)
}

// SidebarSessionCloseButton shares the cell geometry with mouse hit testing.
// Hide the button if there is not room for both an ordinal and the full label.
func SidebarSessionCloseButton(width int) (start, length int) {
	if width < 8 {
		return 0, 0
	}
	return width - 4, 4 // 关闭 occupies four terminal cells.
}

// The depths start at the current row in parent-first order. Skip each
// subtree to find the next sibling, then continue from there for its parent.
// Keep only the four nearest levels so deep histories leave room for titles.
func sidebarHistoryPrefix(depths []int) string {
	if len(depths) == 0 || depths[0] <= 0 {
		return ""
	}
	depth, rest := depths[0], depths[1:]
	var guides [4]string
	first := max(1, depth-len(guides)+1)
	for level := depth; level >= first; level-- {
		for len(rest) > 0 && rest[0] > level {
			rest = rest[1:]
		}
		more := len(rest) > 0 && rest[0] == level
		switch {
		case level == depth && more:
			guides[level-first] = "├─ "
		case level == depth:
			guides[level-first] = "└─ "
		case more:
			guides[level-first] = "│  "
		default:
			guides[level-first] = "   "
		}
	}
	return strings.Join(guides[:depth-first+1], "")
}

func sidebarHistoryRow(name string, width int, hovered bool, depths ...int) string {
	// One gutter cell leaves three ID characters after "subagent-reviewer-"
	// even with a scrollbar in the default 32-column sidebar.
	gutter := fit(" "+sidebarHistoryPrefix(depths), width)
	name = fit(oneLine(name), max(0, width-ansi.StringWidth(gutter)))
	if hovered {
		return SidebarHoverText(gutter + name)
	}
	return workbenchStyle(gutter, workbenchMuted, false) + workbenchStyle(name, workbenchText, false)
}

func workbenchStatus(status string) (string, string) {
	status = oneLine(status)
	state, suffix, _ := strings.Cut(status, " ")
	label, color := state, workbenchMuted
	switch state {
	case "idle":
		label, color = "空闲", "116;192;133"
	case "working", "running":
		label, color = "运行中", workbenchAccent
	case "blocked", "input":
		label, color = "等待回答", "221;190;112"
	case "done":
		label, color = "已完成", "113;181;166"
	case "error":
		label, color = "错误", "218;126;126"
	case "starting", "closing", "stopped":
		label = map[string]string{"starting": "启动中", "closing": "关闭中", "stopped": "已停止"}[state]
		color = workbenchMuted
	}
	if suffix != "" {
		label += " " + suffix
	}
	return label, color
}

// sidebarSessionCards returns only complete two-row cards. The caller must map
// both rows to the same session index; height is the space below the heading.
func sidebarSessionCards(sessions []SessionRow, width, height int) []string {
	if width <= 0 || height < SidebarSessionRows {
		return nil
	}
	count := min(len(sessions), height/SidebarSessionRows)
	rows := make([]string, 0, count*SidebarSessionRows)
	for _, s := range sessions[:count] {
		marker := " "
		if s.Active {
			marker = "›"
		}
		marker = fit(marker, width)
		remaining := max(0, width-ansi.StringWidth(marker))
		id := oneLine(s.ID)
		status, statusColor := workbenchStatus(s.Status)
		if remaining > 0 {
			marker += " "
			remaining--
		}
		// Preserve the ordinal and spend the remaining width on status/unread.
		id = fit(id, remaining)
		remaining -= ansi.StringWidth(id)
		row := workbenchStyle(marker, workbenchAccent, false) + workbenchStyle(id, workbenchText, s.Active)
		if status != "" && remaining > 0 {
			row += " "
			remaining--
			row += workbenchStyle(fit(status, remaining), statusColor, false)
		}
		if start, length := SidebarSessionCloseButton(width); s.Hovered && length > 0 {
			row = ansi.Truncate(row, start-1, "")
			row += strings.Repeat(" ", max(0, start-ansi.StringWidth(row)))
			row += workbenchStyle("关闭", "190;190;190", false)
		}
		name := oneLine(s.Name)
		indent := strings.Repeat(" ", min(2, width))
		name = fit(name, max(0, width-ansi.StringWidth(indent)))
		nameRow := indent + workbenchStyle(name, workbenchText, s.Active)
		if s.Active || s.Hovered {
			background := "60;56;54"
			if s.Active {
				background = "80;73;69"
			}
			highlight := func(line string) string {
				return "\x1b[48;2;" + background + "m" + line + strings.Repeat(" ", max(0, width-ansi.StringWidth(line))) + "\x1b[49m"
			}
			row, nameRow = highlight(row), highlight(nameRow)
		}
		rows = append(rows, row, nameRow)
	}
	return rows
}
