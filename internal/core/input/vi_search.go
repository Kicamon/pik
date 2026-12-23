package input

import "strings"

// viSearch is local to a buffer, independent of the global transcript finder.
type viSearch struct {
	text           string
	backward, word bool
}

// Empty queries repeat the previous literal in the requested direction.
func (v *ViState) SetSearch(text string, backward bool) {
	if text != "" {
		v.search = viSearch{text: text}
	}
	v.search.backward = backward
}

func (q *viSearch) wordAt(b viBuffer, backward bool) bool {
	if b.kind(b.p, false) <= 0 {
		return false
	}
	s, ok := b.object("w", false, 1)
	if ok {
		*q = viSearch{strings.Join(b.chars[s.lo:s.hi], ""), backward, true}
	}
	return ok
}

// Check whole clusters, not byte substrings: a match must not strand the
// cursor inside an emoji or match an accent detached from its base.
func (q viSearch) matchesAt(b viBuffer, p int, needle []string) bool {
	n := len(needle)
	if p+n > len(b.chars) || n == 0 {
		return false
	}
	if q.word && (b.kind(p-1, false) == b.kind(p, false) || b.kind(p+n, false) == b.kind(p+n-1, false)) {
		return false
	}
	for k, ch := range needle {
		if !strings.EqualFold(ch, b.at(p+k)) {
			return false
		}
	}
	return true
}

func (q viSearch) match(b viBuffer, reverse bool, count int) int {
	if q.text == "" || len(b.chars) == 0 {
		return -1
	}
	needle := viText(piEditorSnapshot{text: q.text}).chars
	n := len(needle)
	if n > len(b.chars) {
		return -1
	}
	step := 1
	if q.backward != reverse {
		step = -1
	}
	var matches []int
	for i, p := 0, b.p; i < len(b.chars); i++ {
		p = (p + step + len(b.chars)) % len(b.chars)
		if q.matchesAt(b, p, needle) {
			matches = append(matches, p)
			if len(matches) == count {
				return p
			}
		}
	}
	if len(matches) > 0 {
		return matches[(count-1)%len(matches)]
	}
	return -1
}

// SelectionSize is in visible characters or rows × cells, never rune offsets.
func (m *Editor) SelectionSize() (rows, size int) {
	if !m.Vi.Visual() {
		return 0, 0
	}
	b := viText(m.snapshot())
	s := m.Vi.selection(b)
	if m.Vi.Mode == VisualBlock {
		return len(b.rectangle(m.Vi.anchor)), b.blockWidth(m.Vi.anchor)
	}
	if s.lines {
		return 1 + strings.Count(strings.Join(b.chars[s.lo:s.hi], ""), "\n"), 0
	}
	return 0, s.hi - s.lo
}
