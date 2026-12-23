package input

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
)

type ViMode int

const (
	Insert ViMode = iota
	Normal
	Visual
	VisualLine
	VisualBlock
	Replace
)

type ViState struct {
	Mode        ViMode
	pending     []string
	saved       viSelection
	search      viSearch
	anchor      int
	blockInsert []int
	find        viFind
	registers   map[string]viRegister
	undo, redo  []piEditorSnapshot
	insertion   *viInsertion
	last        viCommand
}

type viSelection struct {
	mode        ViMode
	anchor, end int
}

type viRegister struct {
	text         string
	lines, block bool
}

type viCommand struct {
	op, key, arg, reg     string
	surround              string
	visualLines           bool
	blockRows, blockWidth int
	count                 int
	numbered              bool
	inserted              string // literal payload of a completed insert/change, for dot
}

type viInsertion struct {
	before  piEditorSnapshot // before the entire command, including a deletion
	base    piEditorSnapshot // just before the first inserted character
	command viCommand
}

func (v ViState) Visual() bool {
	return v.Mode == Visual || v.Mode == VisualLine || v.Mode == VisualBlock
}
func (v ViState) Pending() string { return strings.Join(v.pending, "") }
func (v *ViState) CancelPending() { v.pending = nil }
func (v *ViState) rememberSelection(p int) {
	if v.Visual() {
		v.saved = viSelection{v.Mode, v.anchor, p}
	}
}
func (v ViState) Label() string {
	return [...]string{"INSERT", "NORMAL", "VISUAL", "VISUAL LINE", "VISUAL BLOCK", "REPLACE"}[v.Mode]
}

// A pending command is intentionally short. Reparse it on each keystroke so
// Esc and invalid suffixes never leak a count/register into the next command.
func (v *ViState) parse(key string) (viCommand, bool) {
	v.pending = append(v.pending, key)
	keys := v.pending
	if len(keys) > 24 {
		v.pending = nil
		return viCommand{}, false
	}
	pop := func() string {
		if len(keys) == 0 {
			return ""
		}
		k := keys[0]
		keys = keys[1:]
		return k
	}
	c := viCommand{}
	number := func() int {
		n := 0
		for len(keys) > 0 && len(keys[0]) == 1 && keys[0] >= "0" && keys[0] <= "9" && (n > 0 || keys[0] != "0") {
			n = min(9999, 10*n+int(pop()[0]-'0'))
		}
		c.numbered = c.numbered || n > 0
		return max(1, n)
	}
	c.count = number()
	if len(keys) > 0 && keys[0] == "\"" {
		pop()
		c.reg = pop()
		if c.reg == "" {
			return c, false
		}
		if !strings.Contains("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-+*_\"", c.reg) {
			v.pending = nil
			return c, false
		}
		c.count = min(9999, c.count*number())
	}
	c.key = pop()
	if !v.Visual() {
		if c.key == "g" && len(keys) > 0 && (keys[0] == "U" || keys[0] == "u" || keys[0] == "~") {
			c.op = pop()
			c.count = min(9999, c.count*number())
			c.key = pop()
		}
		if c.op == "" && c.key == "Y" {
			c.key, c.reg = "y", "+"
		}
		switch c.key {
		case "d", "c", "y", ">", "<":
			if c.op != "" {
				break
			}
			c.op = c.key
			c.count = min(9999, c.count*number())
			c.key = pop()
			if c.op == "y" && c.key == "Y" {
				c.key = "y"
			}
			if c.key == "s" && (c.op == "d" || c.op == "c" || c.op == "y") {
				c.op += "s"
				c.key = pop()
			}
		}
	}
	if c.key == "" {
		return c, false
	}
	if c.op == "" && !v.Visual() && c.key == "r" && len(keys) > 0 && keys[0] == "s" {
		pop()
		c.op, c.key = "ds", pop()
		if c.key == "" {
			return c, false
		}
	}
	if (c.op == "cs" || c.op == "ds") && !viDelimiter(c.key) {
		v.pending = nil
		return c, false
	}
	if c.key == "g" || (c.key == " " && c.op == "") {
		next := pop()
		if next == "" {
			return c, false
		}
		c.key += next
		if c.key == " c" {
			if len(keys) == 0 {
				return c, false
			}
			c.key += pop()
		}
	}
	switch c.key {
	case "r", "f", "F", "t", "T":
		c.arg = pop()
		if c.arg == "" {
			return c, false
		}
	case "i", "a":
		if c.op != "" || v.Visual() {
			c.arg = pop()
			if c.arg == "" {
				return c, false
			}
		}
	}
	if c.op == "ys" || c.op == "cs" || v.Visual() && c.key == "S" {
		c.surround = pop()
		if c.surround == "" {
			return c, false
		}
	}
	v.pending = nil
	return c, true
}

func (m *Editor) viMove(b viBuffer, p int) {
	p = max(0, min(p, len(b.chars)))
	line := b.start(p)
	row := 0
	for _, ch := range b.chars[:line] {
		if ch == "\n" {
			row++
		}
	}
	m.moveTo(row, b.off[p]-b.off[line])
}

func (m *Editor) viRestore(s piEditorSnapshot) {
	m.Area.ClearSelection()
	m.piRestoreEditor(s)
	m.state = piEditorState{kills: m.state.kills}
}
func (m *Editor) viSplice(b viBuffer, lo, hi int, text string, cursor int) {
	value := strings.Join(b.chars[:lo], "") + text + strings.Join(b.chars[hi:], "")
	m.viRestore(piSnapshotAt(value, cursor))
}

func (v *ViState) selection(b viBuffer) viSpan {
	a := min(v.anchor, len(b.chars))
	if v.Mode == VisualLine {
		return b.lines(a, b.p)
	}
	return viSpan{min(a, b.p), min(len(b.chars), max(a, b.p)+1), false}
}

// Bubbles' mouse API expects viewport coordinates and an exclusive endpoint.
// Move the viewport with each endpoint, then put the real IME cursor back.
func (m *Editor) viHighlight(b viBuffer) {
	s := m.Vi.selection(b)
	at := func(p int) *tea.Cursor {
		m.viMove(b, p)
		m.Area, _ = m.Area.Update(nil)
		return m.Area.Cursor()
	}
	if c := at(s.lo); c != nil {
		m.Area.BeginSelection(c.X, c.Y)
		if c = at(s.hi); c != nil {
			m.Area.ExtendSelection(c.X, c.Y)
		}
		m.Area.EndSelection()
	}
	m.viMove(b, b.p)
}

func (m *Editor) viNormalize() {
	s := m.snapshot()
	b := viText(s)
	p := b.normal(b.p)
	// Vertical movement in the textarea may land between runes of one cluster.
	if p != b.p || b.off[p]-b.off[b.start(p)] != s.col {
		m.viMove(b, p)
		b.p = p
	}
	if m.Vi.Mode == VisualBlock {
		m.Area.ClearSelection()
	} else if m.Vi.Visual() {
		m.viHighlight(b)
	}
}

func (v *ViState) record(before piEditorSnapshot, command viCommand) {
	v.undo = pushSnapshot(v.undo, before)
	v.redo = nil
	v.last = command
}

// TrackViInsert starts one undo group for native typing/paste. Only the main
// editor opts in; text inputs in dialogs continue to use Pi's own bindings.
func (m *Editor) TrackViInsert() {
	if m.Vi.Mode == Insert {
		m.Vi.pending = nil
	}
	if m.Vi.Mode == Insert && m.Vi.insertion == nil {
		s := m.snapshot()
		m.Vi.insertion = &viInsertion{s, s, viCommand{key: "i", count: 1}}
	}
}
func (m *Editor) viEscape() {
	v := &m.Vi
	v.pending = nil
	if v.Visual() {
		v.rememberSelection(viText(m.snapshot()).p)
	}
	m.Area.ClearSelection()
	if v.Mode == Insert || v.Mode == Replace {
		if ins := v.insertion; ins != nil {
			c := ins.command
			// Capture only what was typed on the first row, not the gap
			// between the first and last insertion in the rectangle.
			c.inserted = piRemovedText(m.Value(), ins.base.text)
			m.finishBlock(ins)
			if c.count > 1 && c.op == "" && (c.key == "i" || c.key == "I" || c.key == "a" || c.key == "A") {
				m.Area.InsertString(viRepeat(c.inserted, c.count-1))
			}
			if ins.before.text != m.Value() {
				v.record(ins.before, c)
			}
		}
		v.insertion = nil
		b := viText(m.snapshot())
		if b.p > b.start(b.p) {
			m.viMove(b, b.p-1)
		}
	}
	v.Mode = Normal
}
func viRepeat(s string, n int) string {
	if len(s) == 0 || n <= 0 {
		return ""
	}
	// Bound amplification from a count even when the register is a large paste.
	return strings.Repeat(s, min(n, max(1, piUndoBytes/len(s))))
}

func (m *Editor) undoVi(n int, redo bool) {
	v := &m.Vi
	src, dst := &v.undo, &v.redo
	if redo {
		src, dst = dst, src
	}
	s := m.snapshot()
	for n > 0 && len(*src) > 0 {
		*dst = pushSnapshot(*dst, s)
		i := len(*src) - 1
		s = (*src)[i]
		(*src)[i] = piEditorSnapshot{}
		*src = (*src)[:i]
		n--
	}
	m.viRestore(s)
}

// ViKey is for commands only. Printable insert text and terminal pastes never
// pass through the command parser. A single argument may be a joined emoji.
func (m *Editor) ViKey(key string) tea.Cmd {
	v := &m.Vi
	m.scrollBrowsing = false
	if key == "esc" {
		if v.Pending() != "" {
			v.CancelPending()
		} else {
			m.viEscape()
		}
		return nil
	}
	if v.Mode == Insert {
		if v.Pending() == "ctrl+r" {
			v.pending = nil
			if r, ok := v.register(key); ok && len(key) == 1 {
				if r.lines {
					r.text += "\n"
				}
				m.TrackViInsert()
				return m.Update("", tea.PasteMsg{Content: r.text})
			}
			return nil
		}
		if key == "ctrl+r" {
			v.pending = []string{key}
			return nil
		}
	}
	if v.Mode == Insert || key == "" {
		return nil
	}
	if v.Mode == Replace {
		m.viReplace(key)
		return nil
	}
	c, ready := v.parse(key)
	if !ready {
		return nil
	}
	defer m.viNormalizeIfNormal()
	if c.key == "." && c.op == "" && !v.Visual() {
		last := v.last
		if last.key == "" {
			return nil
		}
		if c.numbered {
			last.count = c.count
			last.numbered = true
		}
		cmd := m.viExecute(last)
		if v.Mode == Insert || v.Mode == Replace {
			if v.Mode == Replace {
				m.viReplace(last.inserted)
			} else {
				m.Area.InsertString(last.inserted)
			}
			m.viEscape()
		}
		return cmd
	}
	return m.viExecute(c)
}

func (m *Editor) viNormalizeIfNormal() {
	if m.Vi.Mode != Insert && m.Vi.Mode != Replace {
		m.viNormalize()
	}
}

func (m *Editor) viReplace(key string) {
	b := viText(m.snapshot())
	if key == "backspace" {
		base := viText(m.Vi.insertion.base)
		if b.p > base.p {
			text := base.at(b.p - 1)
			if b.p-1 >= base.end(base.p) {
				text = ""
			}
			m.viSplice(b, b.p-1, b.p, text, b.off[b.p-1])
		}
		return
	}
	end := min(b.end(b.p), b.p+uniseg.GraphemeClusterCount(key))
	m.viSplice(b, b.p, end, key, b.off[b.p]+utf8.RuneCountInString(key))
}

// PasteVi handles bracketed paste in a modal command/selection. It deliberately
// treats the payload as literal data, never as a sequence containing W or Q.
func (m *Editor) PasteVi(text string) {
	v := &m.Vi
	v.pending = nil
	if v.Visual() {
		v.rememberSelection(viText(m.snapshot()).p)
	}
	if v.Mode == VisualBlock {
		before := m.snapshot()
		saved := v.registers[""]
		if v.registers == nil {
			v.registers = map[string]viRegister{}
		}
		v.registers[""] = viRegister{text: text}
		b := viText(before)
		m.viBlock(b, viCommand{key: "p"}, b.rectangle(v.anchor))
		v.registers[""] = saved
		if before.text != m.Value() {
			v.record(before, viCommand{})
		}
		m.viNormalize()
		return
	}
	if v.Mode == Replace {
		m.viReplace(text)
		return
	}
	before := m.snapshot()
	b := viText(before)
	s := viSpan{b.p, b.p, false}
	if v.Visual() {
		s = v.selection(b)
	} else if b.p < b.end(b.p) {
		s.lo++
		s.hi++
	}
	v.Mode = Normal
	m.viSplice(b, s.lo, s.hi, text, b.off[s.lo]+utf8.RuneCountInString(text))
	if m.Value() != before.text {
		v.record(before, viCommand{key: "a", count: 1, inserted: text})
	}
	after := viText(m.snapshot())
	m.viMove(after, max(s.lo, after.p-1))
	m.viNormalize()
}
