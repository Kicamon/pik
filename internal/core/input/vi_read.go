package input

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ReadCommand deliberately exposes only navigation and yank information.
// A reader has no editor backing it, even temporarily, so a pasted command
// or unsupported operator can never change the draft.
type ReadCommand struct{ command viCommand }

func (v *ViState) ReadKey(key string, mode ViMode) (ReadCommand, bool) {
	v.Mode = mode
	if !v.Visual() && len(v.pending) == 0 {
		switch key {
		case "d", "c", ">", "<", "r":
			return ReadCommand{}, false
		}
	}
	c, ready := v.parse(key)
	if ready && (c.key == "i" || c.key == "a") {
		switch c.arg {
		case "w", "W", "p", "s":
		default:
			if !viDelimiter(c.arg) {
				return ReadCommand{}, false
			}
		}
	}
	return ReadCommand{c}, ready && (c.op == "" || c.op == "y")
}

func (r ReadCommand) Key() string    { return r.command.key }
func (r ReadCommand) Count() int     { return r.command.count }
func (r ReadCommand) Numbered() bool { return r.command.numbered }
func (r ReadCommand) Yank() bool     { return r.command.op == "y" || r.Key() == "y" || r.Key() == "Y" }

// YankRead shares named, unnamed and clipboard registers with the draft.
// Preserve rectangles, but don't insert a newline for a displayed text row.
func (m *Editor) YankRead(c ReadCommand, text string, block bool) tea.Cmd {
	reg := c.command.reg
	if c.Key() == "Y" {
		reg = "+"
	}
	return m.Vi.yank(reg, viRegister{text: text, block: block}, false)
}

// ReadRange carries inclusive rune offsets in an undecorated text window.
// Rendering (including cell widths and soft wrapping) is the caller's job.
type ReadRange struct {
	From, To      int
	Select, Lines bool
}

func readBuffer(text string, offset int) viBuffer {
	return viText(piEditorSnapshot{text: text, col: offset})
}

func (v *ViState) ReadMotion(cmd ReadCommand, text string, offset int) (ReadRange, bool) {
	b := readBuffer(text, offset)
	c := cmd.command
	var s viSpan
	if (c.key == "i" || c.key == "a") && c.arg != "" {
		var ok bool
		s, ok = b.object(c.arg, c.key == "a", c.count)
		if !ok {
			return ReadRange{}, false
		}
	} else {
		to, inclusive, lines, ok := v.motion(b, c)
		if !ok {
			return ReadRange{}, false
		}
		if !cmd.Yank() {
			return ReadRange{To: b.off[b.normal(to)]}, true
		}
		s = viSpan{min(b.p, to), max(b.p, to), false}
		if inclusive && s.hi < len(b.chars) {
			s.hi++
		}
		if lines {
			s = b.lines(b.p, to)
		}
	}
	if s.hi <= s.lo {
		return ReadRange{}, false
	}
	return ReadRange{b.off[s.lo], b.off[s.hi-1], true, s.lines}, true
}

func (v *ViState) ReadWord(text string, offset int, backward bool) bool {
	return v.search.wordAt(readBuffer(text, offset), backward)
}

func (v *ViState) SearchBackward() bool { return v.search.backward }

// Scan a single logical line so searching a long transcript never needs
// a second grapheme-indexed copy of the entire history.
func (v *ViState) ReadMatches(text string) []int {
	q := v.search
	if q.text == "" || !strings.Contains(strings.ToLower(text), strings.ToLower(q.text)) {
		return nil
	}
	b := readBuffer(text, 0)
	needle := readBuffer(q.text, 0).chars
	var found []int
	for pos := 0; pos+len(needle) <= len(b.chars); pos++ {
		if q.matchesAt(b, pos, needle) {
			found = append(found, b.off[pos])
		}
	}
	return found
}
