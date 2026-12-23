package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// A message can contain both renderer-inserted wraps and real newlines.
// Correlate visible text with its source before discarding layout information.
// Only whitespace can be restored: hidden Markdown targets, terminal controls
// and folded content must not appear on the clipboard.
type messageLayout struct {
	start, count int
	source       string
}

func (m messageLayout) annotate(rows []string, spans []ContentSpan) {
	if m.count == 0 || m.start < 0 || m.start+m.count > len(spans) {
		return
	}
	source := Clean(m.source)
	// Standalone fenced code: the first and last newline belong to the
	// fence, not the code, even when the last line has trailing spaces.
	if header, body, ok := strings.Cut(source, "\n"); ok && strings.HasPrefix(header, "```") {
		if code, ok := strings.CutSuffix(strings.TrimSuffix(body, "\n"), "\n```"); ok {
			source = code
		}
	}
	pos, prev := 0, -1
	var previous string
	extend := func(suffix string) {
		if suffix != "" {
			spans[prev].original = previous + suffix
		}
	}
	for i := m.start; i < m.start+m.count; i++ {
		s := &spans[i]
		part := ansi.Cut(ansi.Strip(rows[i]), s.Start, s.End)
		if part == "" {
			// Markdown code fences add a leading/trailing padding row.
			if i == m.start || i == m.start+m.count-1 {
				s.Content = false
			}
			continue
		}
		// The Markdown renderer may collapse a newline and the following
		// indentation to one space. Only join equal runs of visible bytes.
		start := len(source) - len(strings.TrimLeft(source[pos:], " \n"))
		n, ok := sourcePrefix(source[start:], strings.TrimLeft(part, " "))
		if !ok {
			// Bounded resynchronization after Markdown decoration.
			skip := strings.Index(source[pos:min(len(source), pos+len(part)+1024)], part)
			if skip < 0 {
				prev = -1
				continue
			}
			start, n = pos+skip, len(part)
		}
		literal := source[start : start+n]
		gap := source[pos:start]
		if strings.Trim(gap, " \n") == "" {
			switch {
			case prev < 0 && pos == 0:
				literal = source[:start+n]
			case prev >= 0 && i == prev+1 && !strings.Contains(gap, "\n"):
				s.Soft, s.Spaces = true, len(gap)
			case prev >= 0:
				// Each hard display break already contributes one newline.
				if tail, rest, found := strings.Cut(gap, "\n"); found {
					extend(tail)
					for j := prev + 1; j < i; j++ {
						rest = strings.TrimPrefix(rest, "\n")
					}
					literal = rest + literal
				}
			}
		}
		if literal != part {
			s.original = strings.Clone(literal)
		}
		prev, previous, pos = i, literal, start+n
	}
	if prev >= 0 && strings.Trim(source[pos:], " \n") == "" {
		extend(source[pos:])
	}
}

// sourcePrefix maps a display prefix to source bytes. Whitespace runs may
// differ in length, but not a single visible character may be substituted.
func sourcePrefix(source, display string) (int, bool) {
	pos := 0
	for display != "" {
		if display[0] == ' ' {
			display = strings.TrimLeft(display, " ")
			pos = len(source) - len(strings.TrimLeft(source[pos:], " \n"))
			continue
		}
		word, _, _ := strings.Cut(display, " ")
		if !strings.HasPrefix(source[pos:], word) {
			return 0, false
		}
		pos += len(word)
		display = display[len(word):]
	}
	return pos, true
}

// LogicalBounds includes every display row of the same source line.
func (r DocumentRows) LogicalBounds(line int) (lo, hi int) {
	lo, hi = line, line
	for lo > 0 {
		s, _ := r.Span(lo)
		if !s.Soft {
			break
		}
		lo--
	}
	for hi+1 < r.LineCount() {
		s, _ := r.Span(hi + 1)
		if !s.Soft {
			break
		}
		hi++
	}
	return lo, hi
}

// ContentText maps display cells back to the corresponding source slice.
func (r DocumentRows) ContentText(row, lo, hi int) string {
	line := ansi.Strip(r.Line(row))
	part := ansi.Cut(line, lo, hi)
	s, ok := r.Span(row)
	if !ok || s.original == "" {
		return part
	}
	if lo == s.Start && hi == s.End {
		return s.original
	}
	// For a partial selection, don't introduce unseen outer indentation.
	visible := ansi.Cut(line, s.Start, s.End)
	if strings.HasPrefix(s.original, visible) {
		return part
	}
	original := s.original
	if !strings.HasPrefix(visible, " ") {
		original = strings.TrimLeft(original, " \n")
	}
	a, okA := sourcePrefix(original, ansi.Cut(line, s.Start, lo))
	b, okB := sourcePrefix(original, ansi.Cut(line, s.Start, hi))
	if okA && okB && a <= b {
		return original[a:b]
	}
	return part
}

// ToolRows marks only renderer-owned rails, numbered source gutters and
// rules. Keep all leading whitespace after the gutter (source indentation).
func ToolRows(rows []string) DocumentRows {
	spans := make([]ContentSpan, len(rows))
	for i, row := range rows {
		plain := ansi.Strip(row)
		spans[i] = ContentSpan{Content: true, End: ansi.StringWidth(plain)}
		markToolLine(&spans[i], plain, i > 0)
	}
	return RowsWithSpans(rows, spans)
}

func markToolLine(span *ContentSpan, plain string, continuation bool) {
	if len(plain) > 0 && strings.Trim(plain, "─") == "" {
		span.Content = false
		return
	}
	if strings.HasPrefix(plain, "▌ ") {
		span.Start += 2
		plain = strings.TrimPrefix(plain, "▌ ")
	}
	// Matches the exact prefix generated by codeRows, including the
	// blank number column on the continuation of a long source line.
	if prefix, _, ok := strings.Cut(plain, " │ "); ok && prefix != "" && strings.Trim(prefix, " 0123456789") == "" {
		span.Start += len(prefix) + 3
		span.Soft = continuation && strings.TrimSpace(prefix) == ""
	}
	span.Start = min(span.Start, span.End)
}

type toolLayoutRange struct{ start, count, indent int }

func (r toolLayoutRange) annotate(rows []string, spans []ContentSpan) {
	inFrame := false
	for i := r.start; i < r.start+r.count && i < len(spans); i++ {
		s := &spans[i]
		s.Start = min(s.End, s.Start+r.indent)
		part := ansi.Cut(ansi.Strip(rows[i]), s.Start, s.End)
		switch {
		case strings.HasPrefix(part, "╭─") && strings.HasSuffix(part, "╮"):
			inFrame = true
			s.Content = false
			continue
		case inFrame && strings.HasPrefix(part, "╰─") && strings.HasSuffix(part, "╯"):
			inFrame = false
			s.Content = false
			continue
		case inFrame && strings.HasPrefix(part, "│ ") && strings.HasSuffix(part, " │"):
			s.Start += 2
			part = strings.TrimRight(strings.TrimSuffix(strings.TrimPrefix(part, "│ "), " │"), " ")
			s.End = s.Start + ansi.StringWidth(part)
		}
		markToolLine(s, part, i > r.start)
	}
}
