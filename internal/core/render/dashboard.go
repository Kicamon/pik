package render

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/config"
	"pi-goui/internal/core/session"
)

// Dashboard is an immutable presentation snapshot; rendering performs no I/O.
type Dashboard struct {
	Date          time.Time
	Activity      *session.Activity
	HistoryStatus string
	Directory     string
	Git           *GitStatus
	GitReady      bool
	Shortcuts     [][2]string
}

type dashboardColumn struct {
	w int
	t config.Theme
}

func (c dashboardColumn) pair(left, right string) string {
	if ansi.StringWidth(right)+3 > c.w {
		return fit(left, c.w)
	}
	left = fit(left, c.w-ansi.StringWidth(right)-1)
	return left + strings.Repeat(" ", c.w-ansi.StringWidth(left)-ansi.StringWidth(right)) + right
}
func (c dashboardColumn) heading(title, scope string) string {
	title = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.t.Text)).Render(title)
	if ansi.StringWidth(title)+2+ansi.StringWidth(scope) > c.w {
		return fit(title, c.w)
	}
	return c.pair(title, paint(scope, c.t.Dim))
}
func (c dashboardColumn) metric(label, value string) string {
	return c.pair(paint(label, c.t.Muted), paint(value, c.t.Text))
}

// ActivityGrid describes the cells of one rendered snapshot. Its coordinates
// are relative to the document, before the transcript viewport scrolls it.
type ActivityGrid struct {
	activity           *session.Activity
	x, y, weeks, first int
}

func (g ActivityGrid) Cell(x, y int) (time.Time, int, bool) {
	x -= g.x
	y -= g.y
	if g.activity == nil || x < 0 || x >= 2*g.weeks || x%2 != 0 || y < 0 || y >= 7 {
		return time.Time{}, 0, false
	}
	age := g.first - (x/2)*7 - y
	if age < 0 { // remaining days of this week
		return time.Time{}, 0, false
	}
	return g.activity.Today.AddDate(0, 0, -age), g.activity.Turns[age], true
}

func (d Dashboard) Layout(width, height int, t config.Theme) ([]string, ActivityGrid) {
	var grid ActivityGrid
	width = max(1, width)
	margin := max(min(4, width/20), (width-98)/2)
	inner := width - 2*margin
	indent := strings.Repeat(" ", margin)
	var rows []string
	center := func(s string) {
		s = fit(s, inner)
		rows = append(rows, strings.Repeat(" ", (width-ansi.StringWidth(s))/2)+s)
	}
	day := d.Date
	if d.Activity != nil {
		day = d.Activity.Today
	}
	if !day.IsZero() {
		center(paint(day.Format("2006 年 1 月 2 日")+"  星期"+string([]rune("日一二三四五六")[day.Weekday()]), t.Muted))
	}
	if d.HistoryStatus != "" {
		center(paint(d.HistoryStatus, t.Muted))
	}

	// Keep the two sides of each band aligned even when one ranking is empty.
	// Small terminals stack the same widgets; the transcript supplies scrolling.
	const gutter = 6
	column := dashboardColumn{inner, t}
	dual := inner >= 62
	if dual {
		column.w = (inner - gutter) / 2
	}
	band := func(left, right []string) {
		rows = append(rows, "")
		if !dual {
			for _, block := range [][]string{left, right} {
				if len(block) == 0 {
					continue
				}
				if rows[len(rows)-1] != "" {
					rows = append(rows, "")
				}
				for _, s := range block {
					rows = append(rows, indent+fit(s, inner))
				}
			}
			return
		}
		for i := 0; i < max(len(left), len(right)); i++ {
			s := ""
			if i < len(left) {
				s = fit(left[i], column.w)
			}
			if i < len(right) {
				s += strings.Repeat(" ", column.w+gutter-ansi.StringWidth(s)) + fit(right[i], column.w)
			}
			rows = append(rows, indent+s)
		}
	}
	git := column.worktree(d)
	keys := []string{column.heading("› 快捷键", "")}
	for _, k := range d.Shortcuts {
		keys = append(keys, column.pair(paint(k[1], t.Muted), paint(oneLine(k[0]), t.Accent)))
	}
	if a := d.Activity; a != nil {
		today := []string{column.heading("◷ 今日", ""), column.metric("会话", number(a.TodaySessions)), column.metric("轮次", number(a.Turns[0])), column.metric("活跃项目", number(a.TodayProjects)), column.metric("工具调用", number(a.TodayTools)), ""}
		// One blank row, the heading, then a weekday and two spaces.
		grid = ActivityGrid{activity: a, x: margin + 4, y: len(rows) + 2, weeks: min(session.ActivityWeeks, max(1, (column.w-3)/2))}
		grid.first = int(a.Today.Weekday()+6)%7 + (grid.weeks-1)*7
		band(column.heatmap(grid), append(today, git...))
		band(column.ranking(a.Models, false), column.tokens(a))
		band(column.ranking(a.Projects, true), column.week(a))
		// Use the entire final row for bindings, keeping the keys easy to scan.
		if dual {
			left, right := keys[:1], []string{""}
			for i, s := range keys[1:] {
				if i%2 == 0 {
					left = append(left, s)
				} else {
					right = append(right, s)
				}
			}
			band(left, right)
		} else {
			band(keys, nil)
		}
	} else {
		band(git, keys)
	}
	if spare := height - len(rows); spare > 1 {
		rows = append(make([]string, spare/2), rows...)
		grid.y += spare / 2
	}
	return rows, grid
}

func (c dashboardColumn) worktree(d Dashboard) []string {
	rows := []string{c.heading("⑂ Git Worktree", ""), paint(oneLine(filepath.Base(d.Directory)), c.t.Text)}
	g := d.Git
	if g == nil {
		status := "Checking Git…"
		if d.GitReady {
			status = "Git unavailable or no repo"
		}
		return append(rows, paint(status, c.t.Dim))
	}
	state, color := "Clean", c.t.Success
	if g.Truncated {
		state, color = "Partial status", c.t.Warning
	} else if g.Conflicts > 0 {
		state, color = "1 conflict", c.t.Error
		if g.Conflicts > 1 {
			state = fmt.Sprintf("%d conflicts", g.Conflicts)
		}
	} else if g.Staged+g.Modified+g.Untracked > 0 {
		state, color = "Dirty", c.t.Warning
	}
	rows = append(rows, c.pair(paint(oneLine(g.Branch), c.t.Accent), paint(state, color)))
	if g.Staged+g.Modified+g.Untracked > 0 {
		// Wrap between counters so narrow columns don't hide the last count.
		line := fmt.Sprintf("Staged %d", g.Staged)
		for _, part := range []string{fmt.Sprintf("Modified %d", g.Modified), fmt.Sprintf("Untracked %d", g.Untracked)} {
			if len(line)+2+len(part) > c.w {
				rows = append(rows, paint(line, c.t.Muted))
				line = part
			} else {
				line += "  " + part
			}
		}
		rows = append(rows, paint(line, c.t.Muted))
	}
	return rows
}

func (c dashboardColumn) heatmap(grid ActivityGrid) []string {
	a, weeks, first := grid.activity, grid.weeks, grid.first
	rows := []string{c.heading("■ 活动", fmt.Sprintf("%d 周", weeks))}
	total, peak := 0, 0
	for _, n := range a.Turns[:first+1] {
		total += n
		peak = max(peak, n)
	}
	for row, label := range []string{"一", "二", "三", "四", "五", "六", "日"} {
		var line strings.Builder
		line.WriteString(paint(label+"  ", c.t.Dim))
		for w := 0; w < weeks; w++ {
			age := first - w*7 - row
			if age < 0 {
				break
			}
			n := a.Turns[age]
			mark, color := "·", c.t.Dim
			if n > 0 {
				mark = string([]rune("░▒▓█")[(n*4-1)/peak])
				color = c.t.Accent
			}
			if age == 0 && n == 0 {
				mark, color = "□", c.t.Muted
			}
			line.WriteString(paint(mark, color) + " ")
		}
		rows = append(rows, strings.TrimRight(line.String(), " "))
	}
	return append(rows, c.pair(paint(number(total)+" 轮", c.t.Muted), paint("少 ░▒▓█ 多", c.t.Dim)))
}

func (c dashboardColumn) tokens(a *session.Activity) []string {
	rows := []string{c.heading("◈ Token 用量", "近 7 天")}
	if !a.HasUsage {
		return append(rows, paint("暂无用量记录", c.t.Dim))
	}
	s := a.Tokens
	values := []int{s.Input, s.Output, s.CacheRead, s.CacheWrite}
	peak := max(1, s.Input, s.Output, s.CacheRead, s.CacheWrite)
	for i, label := range []string{"输入", "输出", "缓存读取", "缓存写入"} {
		n := values[i]
		w := max(0, c.w-18)
		bars := int(float64(w) * float64(n) / float64(peak))
		if n > 0 && w > 0 {
			bars = max(1, bars)
		}
		left := paint(label, c.t.Muted) + strings.Repeat(" ", 10-ansi.StringWidth(label)) + paint(strings.Repeat("━", bars), c.t.Accent)
		rows = append(rows, c.pair(left, paint(number(n), c.t.Text)))
	}
	return rows
}

func (c dashboardColumn) ranking(values map[string]int, projects bool) []string {
	title, scope, empty := "◆ 模型使用", "近 7 天 · 回复", "暂无模型回复"
	if projects {
		title, scope, empty = "▥ 项目活动", "近 7 天 · 轮次", "暂无项目活动"
	}
	rows := []string{c.heading(title, scope)}
	var names []string
	total := 0
	for name, n := range values {
		if n > 0 {
			names = append(names, name)
			total += n
		}
	}
	if total == 0 {
		return append(rows, paint(empty, c.t.Dim))
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := names[i], names[j]
		if values[a] == values[b] {
			return a < b
		}
		return values[a] > values[b]
	})
	for _, name := range names[:min(4, len(names))] {
		label, n := name, values[name]
		value := fmt.Sprintf("%s  %.0f%%", number(n), 100*float64(n)/float64(total))
		if projects {
			label = filepath.Base(name)
			value = number(n)
		}
		rows = append(rows, c.pair(paint("▪ ", c.t.Accent)+paint(oneLine(label), c.t.Text), paint(value, c.t.Muted)))
	}
	return rows
}

func (c dashboardColumn) week(a *session.Activity) []string {
	rows := []string{c.heading("▦ 每日轮次", "近 7 天")}
	peak := 1
	for _, n := range a.Turns[:7] {
		peak = max(peak, n)
	}
	var chart, days, counts strings.Builder
	for age := 6; age >= 0; age-- {
		n := a.Turns[age]
		mark := "·"
		if n > 0 {
			mark = string([]rune("▁▂▃▄▅▆▇█")[(n*8-1)/peak])
		}
		chart.WriteString(paint(" "+mark+"  ", c.t.Accent))
		days.WriteString(paint(a.Today.AddDate(0, 0, -age).Format("02  "), c.t.Dim))
		counts.WriteString(paint(fmt.Sprintf("%2s  ", number(n)), c.t.Text))
	}
	return append(rows, chart.String(), counts.String(), days.String())
}
