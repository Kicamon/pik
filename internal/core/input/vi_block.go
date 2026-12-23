package input

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// Block columns are display cells on logical lines. If a boundary cuts a
// wide character, include the entire character rather than splitting it.
func (b viBuffer) column(p int) int {
	return uniseg.StringWidth(strings.Join(b.chars[b.start(p):p], ""))
}
func (b viBuffer) blockWidth(anchor int) int {
	a, z := min(anchor, len(b.chars)), b.p
	x, y := b.column(a), b.column(z)
	return max(x+max(1, uniseg.StringWidth(b.at(a))), y+max(1, uniseg.StringWidth(b.at(z)))) - min(x, y)
}
func (b viBuffer) rectangle(anchor int) []viSpan {
	a, z := min(anchor, len(b.chars)), b.p
	x, y := b.column(a), b.column(z)
	left := min(x, y)
	return b.blockSpans(b.start(min(a, z)), max(a, z), left, b.blockWidth(anchor))
}
func (b viBuffer) blockSpans(start, bottom, left, width int) []viSpan {
	right := left + width
	var spans []viSpan
	for start <= bottom {
		end := b.end(start)
		lo, hi, col := start, start, 0
		for hi < end && col < right {
			col += uniseg.StringWidth(b.chars[hi])
			hi++
			if col <= left {
				lo = hi
			}
		}
		spans = append(spans, viSpan{lo, hi, false})
		start = end + 1
	}
	return spans
}

// Textarea supports one contiguous selection. Paint the block on a copy
// of the visible rows only; PositionAt includes scrolling and soft wrapping.
func (m *Editor) blockView(view string) string {
	b := viText(m.snapshot())
	rows := strings.Split(view, "\n")
	style := m.Area.Styles().Focused.Selection
	first := b.start(min(m.Vi.anchor, b.p))
	row := 0
	for _, ch := range b.chars[:first] {
		if ch == "\n" {
			row++
		}
	}
	spans := b.rectangle(m.Vi.anchor)
	for y, line := range rows {
		pos := m.Area.PositionAt(0, y)
		i := pos.Row - row
		if i < 0 || i >= len(spans) {
			continue
		}
		s := spans[i]
		base := b.off[b.start(s.lo)] + pos.Col
		r := []rune(ansi.Strip(line))
		lo := min(len(r), max(0, b.off[s.lo]-base))
		hi := min(len(r), max(0, b.off[s.hi]-base))
		if lo >= hi {
			continue
		}
		x := ansi.StringWidth(string(r[:lo]))
		z := ansi.StringWidth(string(r[:hi]))
		rows[y] = ansi.Cut(line, 0, x) + style.Render(string(r[lo:hi])) + ansi.Cut(line, z, ansi.StringWidth(line))
	}
	return strings.Join(rows, "\n")
}

func (m *Editor) viBlock(b viBuffer, c viCommand, spans []viSpan) tea.Cmd {
	v := &m.Vi
	switch c.key {
	case "I", "A", "x", "d", "c", "s", "y", "Y", "r", "p", "P", "u", "U", "~", ">", "<", "S":
	default:
		return nil
	}
	var pieces, put []string
	if c.key == "p" || c.key == "P" {
		r, ok := v.register(c.reg)
		if !ok {
			return nil
		}
		put = strings.Split(r.text, "\n")
		if len(r.text) > piUndoBytes/((len(spans)+len(put)-1)/len(put)) {
			return nil
		}
	}
	v.Mode = Normal
	var out strings.Builder
	var offsets []int
	last, pos := 0, 0
	for i, s := range spans {
		pieces = append(pieces, strings.Join(b.chars[s.lo:s.hi], ""))
		if c.key == "A" {
			s.lo = s.hi
		} else if c.key == "I" {
			s.hi = s.lo
		}
		out.WriteString(strings.Join(b.chars[last:s.lo], ""))
		pos += b.off[s.lo] - b.off[last]
		offsets = append(offsets, pos)
		switch c.key {
		case "S":
			open, close := viSurround(c.surround)
			out.WriteString(open + pieces[i] + close)
		case "u", "U", "~":
			out.WriteString(viCase(pieces[i], c.key))
		case ">":
			out.WriteString("  " + pieces[i])
		case "<":
			out.WriteString(strings.TrimPrefix(strings.TrimPrefix(pieces[i], " "), " "))
		case "r":
			out.WriteString(viRepeat(c.arg, s.hi-s.lo))
		case "p", "P":
			out.WriteString(put[i%len(put)])
		}
		last = s.hi
	}
	var cmd tea.Cmd
	switch c.key {
	case "Y", "y", "d", "x", "c", "s":
		if c.key == "Y" {
			c.reg = "+"
		}
		copyOnly := c.key == "Y" || c.key == "y"
		cmd = v.yank(c.reg, viRegister{text: strings.Join(pieces, "\n"), block: true}, !copyOnly)
		if copyOnly {
			m.viMove(b, spans[0].lo)
			return cmd
		}
	}
	out.WriteString(strings.Join(b.chars[last:], ""))
	m.viRestore(piSnapshotAt(out.String(), offsets[0]))
	if c.key == "I" || c.key == "A" || c.key == "c" || c.key == "s" {
		v.Mode = Insert
		v.blockInsert = offsets
	}
	return cmd
}

// Only replicate a single insertion at the original cursor. If the user
// navigated and edited elsewhere, keep their literal changes as-is.
func (m *Editor) finishBlock(ins *viInsertion) {
	offsets := m.Vi.blockInsert
	m.Vi.blockInsert = nil
	if len(offsets) < 2 || ins == nil {
		return
	}
	base, after := []rune(ins.base.text), []rune(m.Value())
	at, n := offsets[0], len(after)-len(base)
	if n <= 0 || at > len(base) || string(base[:at]) != string(after[:at]) || string(base[at:]) != string(after[at+n:]) {
		return
	}
	text := string(after[at : at+n])
	if strings.Contains(text, "\n") || len(text) > piUndoBytes/len(offsets) {
		return
	}
	var out strings.Builder
	last := 0
	for _, p := range offsets {
		out.WriteString(string(base[last:p]))
		out.WriteString(text)
		last = p
	}
	out.WriteString(string(base[last:]))
	m.viRestore(piSnapshotAt(out.String(), at+n))
}

func (m *Editor) putBlock(b viBuffer, reg viRegister, c viCommand) {
	p := b.p
	if c.key == "p" && p < b.end(p) {
		p++
	}
	col := b.column(p)
	parts := strings.Split(reg.text, "\n")
	lines := strings.Split(m.Value(), "\n")
	row := m.Area.Line()
	remaining := piUndoBytes
	for i, part := range parts {
		if row+i == len(lines) {
			lines = append(lines, "")
		}
		line := lines[row+i]
		at, w := 0, 0
		g := uniseg.NewGraphemes(line)
		for w < col && g.Next() {
			w += g.Width()
			_, at = g.Positions()
		}
		// Padding short rows at a distant column can be much larger than the register.
		pad := max(0, col-w)
		if pad > remaining || len(part) > (remaining-pad)/c.count {
			return
		}
		remaining -= pad + len(part)*c.count
		prefix := line[:at] + strings.Repeat(" ", pad)
		lines[row+i] = prefix + strings.Repeat(part, c.count) + line[at:]
	}
	m.viRestore(piEditorSnapshot{strings.Join(lines, "\n"), row, utf8.RuneCountInString(strings.Join(b.chars[b.start(p):p], ""))})
}
