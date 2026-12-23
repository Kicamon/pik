package input

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

func lineEnding(lines bool) string {
	if lines {
		return "\n"
	}
	return ""
}

// YankPane stores literal text from any pane in this tab's registers. Only
// explicit system yanks and mouse/clipboard shortcuts leave the application.
func (m *Editor) YankPane(text string, system bool) tea.Cmd {
	reg := ""
	if system {
		reg = "+"
	}
	return m.Vi.yank(reg, viRegister{text: text}, false)
}

func (v *ViState) yank(reg string, r viRegister, cut bool) tea.Cmd {
	if reg == "_" {
		return nil
	}
	if v.registers == nil {
		v.registers = make(map[string]viRegister)
	}
	v.registers[""] = r
	switch {
	case reg == "" || reg == "\"":
		if !cut {
			v.registers["0"] = r
		} else if r.lines || strings.Contains(r.text, "\n") {
			for i := '9'; i > '1'; i-- {
				to, from := string(i), string(i-1)
				if older, ok := v.registers[from]; ok {
					v.registers[to] = older
				} else {
					delete(v.registers, to)
				}
			}
			v.registers["1"] = r
		} else {
			v.registers["-"] = r
		}
	case reg >= "A" && reg <= "Z":
		name := strings.ToLower(reg)
		if old, ok := v.registers[name]; ok {
			if old.lines {
				old.text += "\n"
			}
			r.text = old.text + r.text
		}
		v.registers[name] = r
	default:
		v.registers[reg] = r
	}
	if reg == "+" || reg == "*" {
		if !cut {
			v.registers["0"] = r
		}
		return CopyText(r.text + lineEnding(r.lines))
	}
	return nil
}

func (v ViState) register(name string) (viRegister, bool) {
	if name == "\"" {
		name = ""
	}
	r, ok := v.registers[strings.ToLower(name)]
	return r, ok
}

// ClipboardPut is an already parsed put, not a string to replay as keys.
type ClipboardPut struct{ command viCommand }

func (v *ViState) TakeClipboardPut(key string) (ClipboardPut, bool) {
	if (key != "p" && key != "P") || len(v.pending) < 2 {
		return ClipboardPut{}, false
	}
	// Parse a copy so e.g. "+fp still means find 'p'. Both 2"+p and
	// "+2p should request the clipboard once and put its text twice.
	probe := *v
	c, ready := probe.parse(key)
	if !ready || c.key != key || c.op != "" || (c.reg != "+" && c.reg != "*") {
		return ClipboardPut{}, false
	}
	v.CancelPending()
	return ClipboardPut{c}, true
}

func (v *ViState) CachedClipboard(p ClipboardPut) bool {
	_, ok := v.register(p.command.reg)
	return ok
}

func (m *Editor) ApplyClipboardPut(p ClipboardPut, text string, fresh bool) {
	c := p.command
	if fresh {
		if text == "" {
			return
		}
		if m.Vi.registers == nil {
			m.Vi.registers = make(map[string]viRegister)
		}
		old := m.Vi.registers[c.reg]
		if text != old.text+lineEnding(old.lines) {
			m.Vi.registers[c.reg] = viRegister{text: strings.TrimSuffix(text, "\n"), lines: strings.HasSuffix(text, "\n")}
		}
	}
	m.viExecute(c)
	m.viNormalizeIfNormal()
}

func (m *Editor) viPut(b viBuffer, c viCommand) {
	v := &m.Vi
	r, ok := v.register(c.reg)
	if !ok {
		return
	}
	if r.block && !v.Visual() {
		m.putBlock(b, r, c)
		return
	}
	if v.Visual() {
		s := v.selection(b)
		v.Mode = Normal
		text := viRepeat(r.text, c.count)
		if s.lines || r.lines {
			text = strings.TrimSuffix(viRepeat(r.text+"\n", c.count), "\n")
		}
		m.viSplice(b, s.lo, s.hi, text, b.off[s.lo])
		return
	}
	if r.lines {
		p := b.start(b.p)
		text := viRepeat(r.text+"\n", c.count)
		cursor := b.off[p]
		if c.key == "p" {
			p = b.end(b.p)
			cursor = b.off[p] + 1
			text = "\n" + strings.TrimSuffix(text, "\n")
		}
		m.viSplice(b, p, p, text, cursor)
		return
	}
	p := b.p
	if c.key == "p" && p < b.end(p) {
		p++
	}
	text := viRepeat(r.text, c.count)
	m.viSplice(b, p, p, text, b.off[p]+utf8.RuneCountInString(text))
	after := viText(m.snapshot())
	m.viMove(after, max(p, after.p-1))
}

func viCase(text, op string) string {
	return strings.Map(func(r rune) rune {
		if op == "u" || op == "~" && unicode.IsUpper(r) {
			return unicode.ToLower(r)
		}
		return unicode.ToUpper(r)
	}, text)
}

func (m *Editor) viApply(b viBuffer, c viCommand, s viSpan) tea.Cmd {
	if s.hi < s.lo || s.lo < 0 || s.hi > len(b.chars) {
		return nil
	}
	v := &m.Vi
	v.Mode = Normal
	m.Area.ClearSelection()
	if c.op == ">" || c.op == "<" {
		s = b.lines(s.lo, max(s.lo, s.hi-1))
	}
	text := strings.Join(b.chars[s.lo:s.hi], "")
	switch c.op {
	case "ys", "cs", "ds":
		if c.op != "ys" {
			if s.hi-s.lo < 2 {
				return nil
			}
			text = strings.Join(b.chars[s.lo+1:s.hi-1], "")
		}
		if c.op != "ds" {
			open, close := viSurround(c.surround)
			text = open + text + close
		}
		m.viSplice(b, s.lo, s.hi, text, b.off[s.lo])
		return nil
	case "#":
		m.viSplice(b, s.lo, s.hi, viComment(text), b.off[s.lo])
		return nil
	case ">", "<":
		parts := strings.Split(text, "\n")
		for i, line := range parts {
			if c.op == ">" {
				parts[i] = "  " + line
			} else {
				parts[i] = strings.TrimPrefix(strings.TrimPrefix(line, " "), " ")
			}
		}
		m.viSplice(b, s.lo, s.hi, strings.Join(parts, "\n"), b.off[s.lo])
		return nil
	case "~", "U", "u":
		text = viCase(text, c.op)
		cursor := b.off[s.lo]
		if c.key == "~" {
			cursor = b.off[s.hi]
		}
		m.viSplice(b, s.lo, s.hi, text, cursor)
		return nil
	case "r":
		var out strings.Builder
		for _, ch := range b.chars[s.lo:s.hi] {
			if ch == "\n" {
				out.WriteByte('\n')
			} else {
				out.WriteString(c.arg)
			}
		}
		m.viSplice(b, s.lo, s.hi, out.String(), b.off[s.lo])
		return nil
	}
	var cmd tea.Cmd
	if text != "" || s.lines {
		cmd = v.yank(c.reg, viRegister{text: text, lines: s.lines}, c.op != "y")
	}
	if c.op == "y" {
		m.viMove(b, s.lo)
		return cmd
	}
	if c.op == "d" && s.lines {
		if s.hi < len(b.chars) {
			s.hi++
		} else if s.lo > 0 {
			s.lo--
		}
	}
	m.viSplice(b, s.lo, s.hi, "", b.off[s.lo])
	if c.op == "c" {
		v.Mode = Insert
	} else if s.lines {
		after := viText(m.snapshot())
		m.viMove(after, after.first(after.p))
	}
	return cmd
}

func (m *Editor) viExecute(c viCommand) tea.Cmd {
	v := &m.Vi
	before := m.snapshot()
	b := viText(before)
	p, n := b.p, c.count
	if c.key == "gv" && c.op == "" {
		s := v.saved
		if s.mode != 0 {
			v.rememberSelection(p)
			v.Mode, v.anchor = s.mode, b.normal(s.anchor)
			m.viMove(b, b.normal(s.end))
		}
		return nil
	}
	v.rememberSelection(p)
	defer func() {
		if v.Mode == Insert || v.Mode == Replace {
			v.insertion = &viInsertion{before, m.snapshot(), c}
		} else if c.key != "undo" && c.key != "redo" && m.Value() != before.text {
			v.record(before, c)
		}
	}()
	if c.blockRows > 0 {
		return m.viBlock(b, c, b.blockSpans(b.start(p), b.line(p, c.blockRows-1), b.column(p), c.blockWidth))
	}
	if c.key == " cc" {
		s := b.lines(p, b.line(p, n-1))
		if v.Visual() {
			s = b.lines(p, min(v.anchor, len(b.chars)))
			c.count = 1 + strings.Count(strings.Join(b.chars[s.lo:s.hi], ""), "\n")
		}
		c.op = "#"
		return m.viApply(b, c, s)
	}
	if c.key == "selection" {
		s := viSpan{p, min(len(b.chars), p+n), false}
		if c.visualLines {
			s = b.lines(p, b.line(p, n-1))
		}
		return m.viApply(b, c, s)
	}
	if c.op == "cs" || c.op == "ds" {
		if c.key == "w" || c.key == "W" {
			return nil
		}
		if s, ok := b.object(c.key, true, n); ok {
			return m.viApply(b, c, s)
		}
		return nil
	}
	if c.op == "ys" && c.key == "s" {
		return m.viApply(b, c, viSpan{b.first(p), b.end(b.line(p, n-1)), false})
	}
	if c.op != "" && c.key == c.op {
		return m.viApply(b, c, b.lines(p, b.line(p, n-1)))
	}
	if (c.key == "i" || c.key == "a") && c.arg != "" {
		s, ok := b.object(c.arg, c.key == "a", n)
		if !ok {
			return nil
		}
		if v.Visual() {
			if s.hi > s.lo {
				v.anchor = s.lo
				m.viMove(b, s.hi-1)
			}
			return nil
		}
		return m.viApply(b, c, s)
	}
	switch c.key {
	case "ctrl+d", "ctrl+u", "ctrl+b", "ctrl+f":
		rows := max(1, m.Area.Height())
		if c.key == "ctrl+d" || c.key == "ctrl+u" {
			rows = max(1, rows/2)
		}
		n = min(9999, rows*n)
		if c.key == "ctrl+u" || c.key == "ctrl+b" {
			c.key = "k"
		} else {
			c.key = "j"
		}
		c.count = n
	}
	if c.op == "" && (c.key == "j" || c.key == "k" || c.key == "gj" || c.key == "gk") {
		for range n {
			info := m.Area.LineInfo()
			if strings.HasSuffix(c.key, "j") {
				if m.Area.Line() == m.Area.LineCount()-1 && info.RowOffset+1 >= info.Height {
					break
				}
				m.Area.CursorDown()
			} else {
				if m.Area.Line() == 0 && info.RowOffset == 0 {
					break
				}
				m.Area.CursorUp()
			}
		}
		return nil
	}
	if dest, inclusive, linewise, ok := v.motion(b, c); ok {
		if c.op == "" {
			m.viMove(b, b.normal(dest))
			return nil
		}
		s := viSpan{min(p, dest), max(p, dest), false}
		if inclusive && s.hi < len(b.chars) {
			s.hi++
		}
		if linewise {
			s = b.lines(p, dest)
		}
		if s.hi == s.lo && !s.lines {
			return nil
		}
		return m.viApply(b, c, s)
	}
	if c.op != "" {
		return nil
	}
	if c.key == "v" || c.key == "V" || c.key == "ctrl+v" {
		mode := Visual
		if c.key == "V" {
			mode = VisualLine
		} else if c.key == "ctrl+v" {
			mode = VisualBlock
		}
		if v.Mode == mode {
			v.Mode = Normal
			m.Area.ClearSelection()
			return nil
		}
		if !v.Visual() {
			v.anchor = p
		}
		v.Mode = mode
		return nil
	}
	if v.Mode == VisualBlock && c.key != "o" {
		spans := b.rectangle(v.anchor)
		c.blockRows, c.blockWidth = len(spans), b.blockWidth(v.anchor)
		return m.viBlock(b, c, spans)
	}
	if c.key == "p" || c.key == "P" {
		m.viPut(b, c)
		return nil
	}
	if v.Visual() {
		s := v.selection(b)
		switch c.key {
		case "o":
			v.anchor, p = p, v.anchor
			m.viMove(b, p)
			return nil
		case "x", "d":
			c.op = "d"
		case "Y":
			c.op = "y"
			c.reg = "+"
		case "c", "s":
			c.op = "c"
		case "S":
			c.op = "ys"
		case "y", "<", ">", "u", "U", "~", "r":
			c.op = c.key
		default:
			return nil
		}
		c.key = "selection"
		c.count = s.hi - s.lo
		c.visualLines = s.lines
		if s.lines {
			c.count = 1 + strings.Count(strings.Join(b.chars[s.lo:s.hi], ""), "\n")
		}
		return m.viApply(b, c, s)
	}
	switch c.key {
	case "ctrl+a", "ctrl+x":
		if c.key == "ctrl+x" {
			n = -n
		}
		m.viIncrement(b, n)
	case "i", "I", "a", "A", "R":
		switch c.key {
		case "I":
			p = b.start(p)
		case "a":
			p = min(b.end(p), p+1)
		case "A":
			p = b.end(p)
		}
		m.viMove(b, p)
		v.Mode = Insert
		if c.key == "R" {
			v.Mode = Replace
		}
	case "o", "O":
		at, cursor := b.start(p), b.off[b.start(p)]
		if c.key == "o" {
			at = b.end(p)
			cursor = b.off[at] + 1
		}
		m.viSplice(b, at, at, "\n", cursor)
		v.Mode = Insert
	case "s", "x", "X", "r", "~", "C", "D", "S":
		s := viSpan{p, min(p+n, b.end(p)), false}
		c.op = "d"
		switch c.key {
		case "X":
			s.lo = max(b.start(p), p-n)
			s.hi = p
		case "r", "~":
			if c.key == "r" && s.hi-p < n {
				return nil
			}
			c.op = c.key
		case "C", "D":
			s.hi = b.end(b.line(p, n-1))
		case "S":
			s = b.lines(p, b.line(p, n-1))
		}
		if c.key == "s" || c.key == "S" || c.key == "C" {
			c.op = "c"
		}
		// Store the shorthand, not its expanded operator, for dot.
		action := c
		c.op = ""
		return m.viApply(b, action, s)
	case "u":
		c.key = "undo"
		m.undoVi(n, false)
	case "ctrl+r":
		c.key = "redo"
		m.undoVi(n, true)
	case "gJ":
		hi := b.end(b.line(p, max(1, n-1)))
		if hi == b.end(p) {
			return nil
		}
		parts := strings.Split(strings.Join(b.chars[b.start(p):hi], ""), "\n")
		for i := 1; i < len(parts); i++ {
			parts[i] = strings.TrimLeftFunc(parts[i], unicode.IsSpace)
		}
		m.viSplice(b, b.start(p), hi, strings.Join(parts, " "), b.off[b.end(p)])
	case "  ":
		for i := 0; i < len(b.chars); i++ {
			at := (p + i) % len(b.chars)
			if b.at(at) == "<" && b.at(at+1) == "+" && b.at(at+2) == "+" && b.at(at+3) == ">" {
				m.viSplice(b, at, at+4, "", b.off[at])
				v.Mode = Insert
				break
			}
		}
	}
	return nil
}
