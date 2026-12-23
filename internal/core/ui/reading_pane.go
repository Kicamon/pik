package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/input"
	"pi-goui/internal/core/render"
)

// Read-only panes use terminal cells and immutable rows, exactly like
// mouse selection. Never convert an entire (possibly very long) chat to an
// editable buffer just to move a cursor or copy a few characters.
type readingCursor struct {
	textPoint
	placed bool
	vi     input.ViState
	saved  transcriptSelection
}

type readingPane struct {
	rows      render.DocumentRows
	cursor    *readingCursor
	selection *transcriptSelection
	offset    *int
	height    int
}

func (m *Model) readingPane(t *tab) readingPane {
	if t.pane == detailPane || m.inspectorFullscreen() {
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

func (s transcriptSelection) mode() input.ViMode {
	switch {
	case !s.moved:
		return input.Normal
	case s.block:
		return input.VisualBlock
	case s.linewise:
		return input.VisualLine
	default:
		return input.Visual
	}
}

func (p readingPane) clearSelection() {
	if p.selection.moved {
		p.cursor.saved = *p.selection
		p.cursor.saved.document = render.DocumentRows{} // don't pin an old snapshot
	}
	*p.selection = transcriptSelection{}
}

func (p readingPane) vertical(key string, count int, numbered bool) bool {
	at := p.cursor.textPoint
	left, _ := p.extent(at.line)
	last := p.rows.LineCount() - 1
	col := at.cell - left
	dist := count
	switch key {
	case "gg", "G":
		row := min(last, count-1)
		if key == "G" && !numbered {
			row = last
		}
		step := 1
		if row == last {
			step = -1
		}
		if target, ok := p.seek(row, step, 0, last); ok {
			p.move(target, 0)
		}
		return true
	case "k", "gk":
		dist = -dist
	case "j", "gj":
	case "J", "ctrl+d":
		dist *= max(1, p.height/2)
	case "K", "ctrl+u":
		dist *= -max(1, p.height/2)
	case "pageup", "ctrl+b":
		dist *= -p.height
	case "pagedown", "ctrl+f":
		dist *= p.height
	default:
		return false
	}
	step := 1
	if dist < 0 {
		step = -1
	}
	row := at.line + dist
	if row < 0 || row > last {
		step = -step
		row = min(last, max(0, row))
	}
	if target, ok := p.seek(row, step, 0, last); ok {
		start, _ := p.extent(target)
		p.move(target, start+col)
	}
	return true
}

func (m *Model) readingKey(t *tab, p readingPane, chord, text string) tea.Cmd {
	p.align()
	v, s := &p.cursor.vi, p.selection
	if s.document != p.rows || s.dragging {
		*s = transcriptSelection{}
	}
	if s.moved && (m.cfg.Keys.Match("tui.input.copy", chord) || m.cfg.Keys.Match("app.message.copy", chord)) {
		chord, text = "shift+y", "Y"
	}
	if chord == "escape" || chord == "ctrl+c" || chord == "q" && v.Pending() == "" {
		if v.Pending() != "" {
			v.CancelPending()
			return nil
		}
		if s.moved {
			p.clearSelection()
			return nil
		}
		if m.inspectorFullscreen() || t.pane == detailPane && chord == "escape" {
			m.backInspector()
			return nil
		}
		return m.leaveReading(t)
	}
	key := text
	if key == "" {
		key = map[string]string{"left": "h", "backspace": "h", "right": "l", "home": "0", "end": "$", "down": "j", "up": "k", "ctrl+home": "gg", "ctrl+end": "G"}[chord]
		if key == "" {
			key = chord
		}
	}
	if v.Pending() == "" && (key == "/" || key == "?") {
		m.searching, m.search = key, ""
		m.pauseReading(t)
		return nil
	}
	c, ready := v.ReadKey(key, s.mode())
	if !ready {
		return nil
	}
	key = c.Key()
	at := p.cursor.textPoint
	latest := key == "G" && !c.Numbered() && !s.moved && !c.Yank()
	switch key {
	case "v", "V", "ctrl+v":
		if c.Yank() {
			return nil
		}
		lines, block := key == "V", key == "ctrl+v"
		if s.moved && s.linewise == lines && s.block == block {
			p.clearSelection()
		} else {
			if !s.moved {
				*s = transcriptSelection{document: p.rows, anchor: at, end: at, moved: true}
			}
			s.linewise, s.block = lines, block
		}
	case "gv":
		old := p.cursor.saved
		if c.Yank() || !old.moved || max(old.anchor.line, old.end.line) >= p.rows.LineCount() {
			return nil
		}
		old.document = p.rows
		old.anchor = p.snap(old.anchor)
		*s = old
		p.move(old.end.line, old.end.cell)
	case "o":
		if s.moved {
			target := s.anchor
			s.anchor = s.end
			p.move(target.line, target.cell)
		}
	case "y", "Y":
		if !s.moved {
			// yy counts source lines; j/k still navigate display rows.
			_, end := p.rows.LogicalBounds(at.line)
			for n := 1; n < c.Count(); n++ {
				next, ok := p.seek(end+1, 1, 0, p.rows.LineCount()-1)
				if !ok {
					break
				}
				_, end = p.rows.LogicalBounds(next)
			}
			*s = transcriptSelection{document: p.rows, anchor: at, end: textPoint{line: end}, moved: true, linewise: true}
		}
	case "n", "N", "*", "#":
		if !p.search(key, c.Count()) {
			t.notify("没有匹配项")
			return nil
		}
		if c.Yank() {
			*s = transcriptSelection{document: p.rows, anchor: at, end: p.cursor.textPoint, moved: true}
		}
	default:
		if p.vertical(key, c.Count(), c.Numbered()) {
			if c.Yank() {
				*s = transcriptSelection{document: p.rows, anchor: at, end: p.cursor.textPoint, moved: true, linewise: true}
			}
		} else if !p.motion(c) {
			return nil
		}
	}
	if c.Yank() && s.moved {
		value, block := s.text(), s.block
		p.clearSelection()
		p.move(at.line, at.cell)
		if value != "" {
			t.notify("已复制")
			return t.editor.YankRead(c, value, block)
		}
		return nil
	}
	if len(t.dialogs) > 0 && t.dialogs[0].preview != nil {
		return nil
	}
	if latest {
		if t.pane == chatPane {
			t.follow = true
			m.clampScroll(t)
		} else if m.inspector.view().Conversation {
			m.inspector.followPaused = false
		}
	} else {
		switch key {
		case "gg", "k", "gk", "K", "ctrl+u", "ctrl+b", "pageup", "*", "#", "n", "N":
			m.pauseReading(t)
		default:
			if s.moved || p.cursor.line < at.line || *p.offset+p.height < p.rows.LineCount() {
				m.pauseReading(t)
			}
		}
	}
	if t.pane == chatPane {
		t.noteScroll()
	}
	return nil
}

func (m *Model) pauseReading(t *tab) {
	if t.pane == chatPane {
		t.follow = false
	}
	if (t.pane == detailPane || m.inspectorFullscreen()) && m.inspector.view().Conversation {
		m.inspector.followPaused = true
	}
}
