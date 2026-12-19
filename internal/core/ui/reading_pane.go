package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/render"
)

// Both read-only panes use terminal cells and immutable rows, exactly like
// mouse selection. Never convert an entire (possibly very long) chat to an
// editable buffer just to move a cursor or copy a few characters.
type readingCursor struct {
	textPoint
	placed, pendingG bool
}

type readingPane struct {
	rows      render.DocumentRows
	cursor    *readingCursor
	selection *transcriptSelection
	offset    *int
	height    int
}

func (m *Model) readingPane(t *tab) readingPane {
	if t.pane == detailPane {
		i := &m.inspector
		return readingPane{i.rows, &i.cursor, &i.selection, &i.offset, max(1, m.inspectorBodyHeight())}
	}
	return readingPane{t.doc.DocumentRows, &t.chatCursor, &t.selection, &t.offset, m.transcriptHeight(t)}
}

func (p readingPane) extent(row int) (int, int) {
	if span, ok := p.rows.Span(row); ok {
		return span.Start, span.End
	}
	return 0, ansi.StringWidth(strings.TrimRight(ansi.Strip(p.rows.Line(row)), " "))
}

// Skip bubble borders and inter-message padding, including in right-aligned
// user bubbles. A bounded viewport may contain no selectable text.
func (p readingPane) seek(row, step, lo, hi int) (int, bool) {
	for ; row >= lo && row <= hi; row += step {
		if span, ok := p.rows.Span(row); !ok || span.Content {
			return row, true
		}
	}
	return 0, false
}

func (p readingPane) snap(point textPoint) textPoint {
	lo, hi := p.extent(point.line)
	point.cell = max(lo, min(point.cell, hi-1))
	if point.cell > lo {
		point.cell, _ = cellSpan(p.rows.Line(point.line), point.cell)
	}
	return point
}

func (p readingPane) visiblePoint() textPoint {
	bottom := min(p.rows.LineCount()-1, *p.offset+p.height-1)
	top := min(bottom, *p.offset)
	at := p.cursor.textPoint
	if !p.cursor.placed || at.line > bottom {
		at = textPoint{line: bottom}
		// Enter on actual text, not the empty margin below the last reply.
		for row := bottom; row >= top; row-- {
			if lo, hi := p.extent(row); hi > lo {
				at.line = row
				break
			}
		}
	} else if at.line < top {
		at = textPoint{line: top}
	}
	if row, ok := p.seek(at.line, -1, top, bottom); ok {
		at.line = row
	} else if row, ok := p.seek(at.line, 1, top, bottom); ok {
		at.line = row
	}
	return p.snap(at)
}

func (p readingPane) align() {
	p.cursor.textPoint = p.visiblePoint()
	p.cursor.placed = true
}

func (p readingPane) move(row, cell int) {
	at := p.snap(textPoint{row, cell})
	p.cursor.textPoint = at
	*p.offset = min(at.line, max(*p.offset, at.line-p.height+1))
	if s := p.selection; s.moved {
		s.end = at
	}
}

func (m *Model) readingKey(t *tab, key string) tea.Cmd {
	p := m.readingPane(t)
	p.align()
	s := p.selection
	if s.document != p.rows || s.dragging {
		*s = transcriptSelection{}
	}
	if s.moved && (m.cfg.Keys.Match("tui.input.copy", key) || m.cfg.Keys.Match("app.message.copy", key)) {
		key = "y"
	}
	at := p.cursor.textPoint
	lo, hi := p.extent(at.line)
	last := p.rows.LineCount() - 1
	if key == "g" && !p.cursor.pendingG {
		p.cursor.pendingG = true
		return nil
	}
	p.cursor.pendingG = false
	switch key {
	case "escape", "ctrl+c", "q":
		if s.moved {
			*s = transcriptSelection{}
		} else if t.pane == detailPane && key == "escape" {
			m.backInspector()
		} else {
			m.setPane(t, draftPane)
		}
		return nil
	case "v", "shift+v":
		lines := key == "shift+v"
		if s.moved && s.linewise == lines {
			*s = transcriptSelection{}
		} else {
			*s = transcriptSelection{document: p.rows, anchor: at, end: at, moved: true, linewise: lines}
		}
	case "y", "shift+y":
		if !s.moved {
			*s = transcriptSelection{document: p.rows, anchor: at, end: at, moved: true, linewise: true}
		}
		text := s.text()
		*s = transcriptSelection{}
		if text != "" {
			return copySelection(t, text)
		}
	case "h", "left", "backspace":
		p.move(at.line, max(lo, at.cell-1))
	case "l", "right":
		_, end := cellSpan(p.rows.Line(at.line), at.cell)
		p.move(at.line, end)
	case "0", "home", "shift+h":
		p.move(at.line, lo)
	case "$", "shift+4", "end", "shift+l":
		p.move(at.line, hi-1)
	case "g", "shift+g", "ctrl+home", "ctrl+end", "j", "down", "k", "up", "shift+j", "shift+k", "pageup", "pagedown":
		step, dist := 1, 1
		switch key {
		case "g", "ctrl+home":
			step, dist = -1, last+1
		case "shift+g", "ctrl+end":
			dist = last + 1
		case "k", "up":
			step = -1
		case "shift+j":
			dist = max(1, p.height/2)
		case "shift+k":
			step, dist = -1, max(1, p.height/2)
		case "pageup":
			step, dist = -1, p.height
		case "pagedown":
			dist = p.height
		}
		target := at.line + step*dist
		if target < 0 || target > last {
			target = min(last, max(0, target))
			step = -step
		}
		if row, ok := p.seek(target, step, 0, last); ok {
			start, _ := p.extent(row)
			col := at.cell - lo
			if dist > last {
				col = 0
			}
			p.move(row, start+col)
		}
	default:
		return nil
	}
	// Reading older lines or starting a selection should not race a stream.
	// Explicitly jumping to the latest reply resumes following it.
	latest := key == "shift+g" || key == "ctrl+end"
	pause := s.moved || p.cursor.line < at.line || *p.offset+p.height < p.rows.LineCount()
	if t.pane == chatPane {
		if latest {
			t.follow = true
			m.clampScroll(t)
		} else if pause {
			t.follow = false
		}
		t.noteScroll()
	} else if m.inspector.view().Conversation && (latest || pause) {
		m.inspector.followPaused = !latest
	}
	return nil
}
