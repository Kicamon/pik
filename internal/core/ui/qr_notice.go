package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Compact terminal QR codes encode two modules per cell, with a space
// representing two dark modules. Never run their rows through Fields or Wrap.
type qrNotice struct {
	title, caption string
	width          int
	rows           []string
}

func parseQRNotice(clean string) *qrNotice {
	if !strings.Contains(clean, "▄▄▄▄▄▄▄▄") {
		return nil
	}
	lines := strings.Split(clean, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "▄▄▄▄▄▄▄▄") || strings.Trim(line, "▄") != "" {
			continue
		}
		// qrcode-terminal's small format has a one-module border around
		// a 21, 25, ... 177 module square and pads the last half-row.
		w := utf8.RuneCountInString(line)
		end := i + 1 + w/2
		if w < 23 || w > 179 || (w-23)%4 != 0 || end > len(lines) {
			continue
		}
		valid := true
		for _, row := range lines[i+1 : end] {
			if utf8.RuneCountInString(row) != w || !strings.HasPrefix(row, "█") || !strings.HasSuffix(row, "█") || strings.Trim(row, " █▀▄") != "" {
				valid = false
				break
			}
		}
		if valid {
			return &qrNotice{
				title:   strings.Join(strings.Fields(strings.Join(lines[:i], " ")), " "),
				caption: strings.TrimSpace(strings.Join(lines[end:], "\n")),
				width:   w,
				rows:    lines[i:end],
			}
		}
	}
	return nil
}

func (m *Model) qrBox(t *tab, now time.Time) toastBox {
	q := t.qr
	title, hint := q.title, "点击关闭"
	if title == "" {
		title = "扫码"
	}
	if t.pendingSlash != nil {
		key := m.compactKey("app.interrupt", "")
		if key == "esc" {
			key = "esc esc"
			if now.Before(t.interruptUntil) {
				key = "再按 esc"
			}
		}
		hint = key + " 取消"
		if t.interruptRequested {
			hint = "正在中止…"
		}
		if t.toast.text != "" && now.Before(t.toast.expires) {
			title, _, _ = strings.Cut(t.toast.text, "\n")
		}
	}
	// On short terminals the code can cover the editor. Drop decoration
	// and the optional caption before ever clipping a single module.
	cols := m.mainWidth()
	width := min(cols, q.width+6)
	heading := func(s string) string { return m.paint(fitLine(s, width), m.cfg.Theme.Accent) }
	var rows []string
	if cols < q.width || m.height < len(q.rows)+1 {
		rows = []string{heading(fmt.Sprintf("请放大窗口至 %d×%d", q.width, len(q.rows)+1)), heading(hint)}
	} else {
		label := fitLine(title, max(1, width-ansi.StringWidth(hint)-1))
		rows = append(rows, heading(label+" "+hint))
		white := lipgloss.Color("#ffffff")
		margin := lipgloss.NewStyle().Background(white).Foreground(white)
		code := lipgloss.NewStyle().Background(lipgloss.Color("#000000")).Foreground(white)
		pad := (width - q.width) / 2
		left := margin.Render(strings.Repeat(" ", pad))
		right := margin.Render(strings.Repeat(" ", width-q.width-pad))
		blank := margin.Render(strings.Repeat(" ", width))
		yPad := min(2, (m.height-1-len(q.rows))/2)
		for range yPad {
			rows = append(rows, blank)
		}
		for i, row := range q.rows {
			style := code
			if i == 0 {
				// The unused upper half of the top border is quiet space.
				style = margin
			}
			rows = append(rows, left+style.Render(row)+right)
		}
		for range yPad {
			rows = append(rows, blank)
		}
		if room := m.transcriptHeight(t) - len(rows); q.caption != "" && room > 0 {
			caption := strings.Split(ansi.Hardwrap(q.caption, width, true), "\n")
			if len(caption) <= room {
				for _, line := range caption {
					rows = append(rows, heading(line))
				}
			}
		}
	}
	return toastBox{x: max(0, cols-width-1), y: transcriptTop, width: width, height: len(rows), rows: rows}
}
