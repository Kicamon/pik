package ui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/input"
)

// Only materialize the content needed for a motion. Ordinary row navigation
// never builds a text window, and search releases each logical line as it goes.
type readRow struct {
	line, left, offset int
	text               string
}
type readWindow struct {
	text string
	rows []readRow
}

func (p readingPane) window(first, last int) readWindow {
	var w readWindow
	var buf strings.Builder
	offset := 0
	for row := first; row <= last; row++ {
		span, scoped := p.rows.Span(row)
		if scoped && !span.Content {
			continue
		}
		if len(w.rows) > 0 {
			if span.Soft {
				buf.WriteString(strings.Repeat(" ", span.Spaces))
				offset += span.Spaces
			} else {
				buf.WriteByte('\n')
				offset++
			}
		}
		left, right := p.extent(row)
		part := ansi.Cut(ansi.Strip(p.rows.Line(row)), left, right)
		w.rows = append(w.rows, readRow{row, left, offset, part})
		buf.WriteString(part)
		offset += utf8.RuneCountInString(part)
	}
	w.text = buf.String()
	return w
}
func (w readWindow) offset(at textPoint) int {
	for _, r := range w.rows {
		if at.line == r.line {
			return r.offset + utf8.RuneCountInString(ansi.Cut(r.text, 0, max(0, at.cell-r.left)))
		}
	}
	return 0
}
func (w readWindow) point(offset int) textPoint {
	i := sort.Search(len(w.rows), func(i int) bool { return w.rows[i].offset > offset }) - 1
	r := w.rows[max(0, i)]
	chars := []rune(r.text)
	return textPoint{r.line, r.left + ansi.StringWidth(string(chars[:min(len(chars), max(0, offset-r.offset))]))}
}

func (p readingPane) motion(c input.ReadCommand) bool {
	at := p.cursor.textPoint
	lo, hi := p.rows.LogicalBounds(at.line)
	// Objects, paragraph and word motions can span logical lines. Expand
	// around the caret only if the result meets the edge of our window.
	expand := false
	switch c.Key() {
	case "i", "a", "%", "(", ")", "{", "}", "w", "W", "e", "E", "ge", "gE", "b", "B":
		expand = true
	}
	last := p.rows.LineCount() - 1
	for radius := max(8, c.Count()); ; radius *= 2 {
		if expand {
			lo, _ = p.rows.LogicalBounds(max(0, at.line-radius))
			_, hi = p.rows.LogicalBounds(min(last, at.line+radius))
		}
		w := p.window(lo, hi)
		if len(w.rows) == 0 {
			return false
		}
		r, ok := p.cursor.vi.ReadMotion(c, w.text, w.offset(at))
		if expand && (lo > 0 || hi < last) {
			if !ok || (lo > 0 && (w.point(r.To).line == lo || r.Select && w.point(r.From).line == lo)) ||
				(hi < last && w.point(r.To).line == hi) {
				continue
			}
		}
		if !ok {
			return false
		}
		if r.Select {
			*p.selection = transcriptSelection{anchor: p.snap(w.point(r.From)), document: p.rows, moved: true, linewise: r.Lines}
		}
		end := w.point(r.To)
		p.move(end.line, end.cell)
		return true
	}
}

func (p readingPane) search(key string, count int) bool {
	at := p.cursor.textPoint
	v := &p.cursor.vi
	lo, hi := p.rows.LogicalBounds(at.line)
	current := p.window(lo, hi)
	if len(current.rows) == 0 {
		return false
	}
	origin := current.offset(at)
	if key == "*" || key == "#" {
		if !v.ReadWord(current.text, origin, key == "#") {
			return false
		}
	}
	backward := v.SearchBackward() != (key == "N")
	start := lo
	last := p.rows.LineCount() - 1
	var found []textPoint
	wrapped := false
	for {
		w := current
		if lo != start {
			w = p.window(lo, hi)
		}
		matches := v.ReadMatches(w.text)
		for i := range matches {
			if backward {
				i = len(matches) - 1 - i
			}
			pos := matches[i]
			if lo == start {
				before := pos <= origin
				if backward {
					before = pos >= origin
				}
				if before != wrapped {
					continue
				}
			}
			found = append(found, w.point(pos))
			if len(found) == count {
				break
			}
		}
		if len(found) == count || (lo == start && wrapped) {
			break
		}
		next := (hi + 1) % (last + 1)
		if backward {
			next = (lo + last) % (last + 1)
		}
		lo, hi = p.rows.LogicalBounds(next)
		wrapped = lo == start
	}
	if len(found) == 0 {
		return false
	}
	to := found[(count-1)%len(found)]
	p.move(to.line, to.cell)
	return true
}
