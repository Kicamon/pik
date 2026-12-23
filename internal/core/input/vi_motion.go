package input

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// Vi commands address grapheme clusters. Only the boundary with textarea uses
// rune columns; neither byte offsets nor display cells are editing positions.
type viBuffer struct {
	chars []string
	off   []int // rune offsets including the end sentinel
	p     int
}

func viText(s piEditorSnapshot) viBuffer {
	b := viBuffer{off: []int{0}}
	g := uniseg.NewGraphemes(s.text)
	for g.Next() {
		b.chars = append(b.chars, g.Str())
		b.off = append(b.off, b.off[len(b.off)-1]+len(g.Runes()))
	}
	pos := piEditorOffset(s)
	b.p = sort.Search(len(b.off), func(i int) bool { return b.off[i] > pos }) - 1
	return b
}

func (b viBuffer) at(i int) string {
	if i < 0 || i >= len(b.chars) {
		return ""
	}
	return b.chars[i]
}
func (b viBuffer) start(p int) int {
	for p > 0 && b.chars[p-1] != "\n" {
		p--
	}
	return p
}
func (b viBuffer) end(p int) int {
	for p < len(b.chars) && b.chars[p] != "\n" {
		p++
	}
	return p
}
func (b viBuffer) normal(p int) int {
	p = min(max(0, p), len(b.chars))
	if (p == len(b.chars) || b.at(p) == "\n") && p > 0 && b.at(p-1) != "\n" {
		return p - 1
	}
	return p
}
func (b viBuffer) first(p int) int {
	p = b.start(p)
	for p < len(b.chars) && b.at(p) != "\n" && b.kind(p, false) == 0 {
		p++
	}
	return p
}
func (b viBuffer) line(p, delta int) int {
	p = b.start(p)
	for ; delta > 0; delta-- {
		next := b.end(p) + 1
		if next > len(b.chars) {
			break
		}
		p = next
	}
	for ; delta < 0 && p > 0; delta++ {
		p = b.start(p - 1)
	}
	return p
}

// Whitespace, keyword, punctuation. WORD motions merge the latter two.
func (b viBuffer) kind(i int, big bool) int {
	if i < 0 || i >= len(b.chars) {
		return -1
	}
	r, _ := utf8.DecodeRuneInString(b.chars[i])
	if unicode.IsSpace(r) {
		return 0
	}
	if !big && unicode.Is(unicode.Han, r) {
		return 3
	}
	if big || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) {
		return 1
	}
	return 2
}
func (b viBuffer) word(p int, key string) int {
	big := key == strings.ToUpper(key) || key == "gE"
	kind := func(i int) int { return b.kind(i, big) }
	switch key {
	case "w", "W":
		for k := kind(p); k > 0 && kind(p) == k; {
			p++
		}
		for kind(p) == 0 {
			p++
		}
	case "b", "B":
		p--
		for kind(p) == 0 {
			p--
		}
		for k := kind(p); k > 0 && kind(p-1) == k; {
			p--
		}
	case "e", "E":
		p++
		for kind(p) == 0 {
			p++
		}
		for k := kind(p); k > 0 && kind(p+1) == k; {
			p++
		}
	case "ge", "gE":
		for k := kind(p); k > 0 && kind(p) == k; {
			p--
		}
		for kind(p) == 0 {
			p--
		}
	}
	return max(0, min(p, len(b.chars)))
}

type viFind struct{ key, char string }

func (b viBuffer) find(f viFind, count int, again, reverse bool) (int, bool) {
	direction := 1
	if f.key == "F" || f.key == "T" {
		direction = -1
	}
	if reverse {
		direction = -direction
	}
	p := b.p
	till := f.key == "t" || f.key == "T"
	if again && till && b.at(p+direction) == f.char {
		p += direction
	}
	for count > 0 {
		p += direction
		if b.at(p) == "" || b.at(p) == "\n" {
			return b.p, false
		}
		if b.at(p) == f.char {
			count--
		}
	}
	if till {
		p -= direction
	}
	return p, true
}

var viPairs = map[string]string{
	"(": ")", "[": "]", "{": "}", "<": ">",
	"“": "”", "‘": "’", "（": "）", "【": "】", "《": "》", "「": "」", "『": "』",
}

func viDelimiter(key string) bool {
	switch key {
	case "b", "B", "\"", "'", "`":
		return true
	}
	for open, close := range viPairs {
		if key == open || key == close {
			return true
		}
	}
	return false
}

func (b viBuffer) pair(p, dir int, open, close string) int {
	depth := 0
	for ; p >= 0 && p < len(b.chars); p += dir {
		switch b.at(p) {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return p
			}
		}
	}
	return -1
}
func (b viBuffer) matching() int {
	for p := b.p; p < len(b.chars) && b.at(p) != "\n"; p++ {
		for open, close := range viPairs {
			switch b.at(p) {
			case open:
				return b.pair(p, 1, open, close)
			case close:
				return b.pair(p, -1, close, open)
			}
		}
	}
	return -1
}

// All edits consume half-open spans. For a linewise span, hi is BEFORE
// the last newline. Deleting, changing and putting then each handle the
// separator exactly once, including on an unterminated final line.
type viSpan struct {
	lo, hi int
	lines  bool
}

func (b viBuffer) lines(a, z int) viSpan {
	return viSpan{b.start(min(a, z)), b.end(max(a, z)), true}
}
func (b viBuffer) object(key string, around bool, count int) (viSpan, bool) {
	p := b.p
	lo, hi := -1, -1
	switch key {
	case "s", "p":
		return b.unitObject(key, around, count)
	case "w", "W":
		kind := func(i int) int { return b.kind(i, key == "W") }
		if kind(p) < 0 {
			return viSpan{}, false
		}
		lo, hi = p, p+1
		for kind(lo-1) == kind(p) && b.at(lo-1) != "\n" {
			lo--
		}
		for kind(hi) == kind(p) && b.at(hi) != "\n" {
			hi++
		}
		for n := 1; n < count && hi < len(b.chars); n++ {
			for kind(hi) == 0 {
				hi++
			}
			for k := kind(hi); k > 0 && kind(hi) == k; {
				hi++
			}
		}
		if around {
			end := hi
			for kind(hi) == 0 && b.at(hi) != "\n" {
				hi++
			}
			if hi == end {
				for kind(lo-1) == 0 && b.at(lo-1) != "\n" {
					lo--
				}
			}
		}
		return viSpan{lo, hi, false}, true
	case "\"", "'", "`":
		// Pair unescaped quotes within the current paragraph, including
		// multi-line strings. A count selects successive quoted ranges.
		start := b.start(p)
		for start > 0 && b.at(start-2) != "\n" {
			start = b.start(start - 1)
		}
		escaped, opened := false, false
		for i := start; i < len(b.chars); i++ {
			if i > p && b.at(i) == "\n" && b.at(i+1) == "\n" {
				break
			}
			if b.at(i) == key && !escaped {
				if !opened {
					if lo < 0 {
						lo = i
					}
				} else if i < p {
					lo = -1
				} else {
					count--
					if count == 0 {
						hi = i
						break
					}
				}
				opened = !opened
			}
			escaped = b.at(i) == "\\" && !escaped
		}
	default:
		if key == "b" {
			key = "("
		} else if key == "B" {
			key = "{"
		}
		for open, close := range viPairs {
			if key != open && key != close {
				continue
			}
			depth := 0
			for i := p; i >= 0; i-- {
				if i != p && b.at(i) == close {
					depth++
				}
				if b.at(i) != open {
					continue
				}
				if depth > 0 {
					depth--
					continue
				}
				count--
				if count == 0 {
					lo = i
					hi = b.pair(i, 1, open, close)
					break
				}
			}
		}
	}
	if lo < 0 || hi < 0 {
		return viSpan{}, false
	}
	if around {
		hi++
	} else {
		lo++
	}
	return viSpan{lo, hi, false}, true
}

// The returned target may be the exclusive end of a line. A stand-alone
// movement clamps it to a normal cursor only after operators have used it.
func (v *ViState) motion(b viBuffer, c viCommand) (target int, inclusive, linewise, ok bool) {
	p, n := b.p, c.count
	switch c.key {
	case "h":
		p = max(b.start(p), p-n)
	case "l", " ":
		p = min(b.end(p), p+n)
	case "0":
		p = b.start(p)
	case "^", "H":
		p = b.first(p)
	case "(", ")", "{", "}":
		p = b.unitMotion(c.key, n)
	case "n", "N", "*", "#":
		if c.key == "*" || c.key == "#" {
			if !v.search.wordAt(b, c.key == "#") {
				return 0, false, false, false
			}
		}
		p = v.search.match(b, c.key == "N", n)
	case "enter":
		p = b.line(p, n)
	case "$", "L":
		p = b.end(b.line(p, n-1))
	case "|":
		p = min(b.end(p), b.start(p)+n-1)
	case "j", "k", "+", "-":
		if c.key == "k" || c.key == "-" {
			n = -n
		}
		p = b.first(b.line(p, n))
		linewise = true
	case "gg", "G":
		p = b.line(0, n-1)
		if c.key == "G" && !c.numbered {
			p = len(b.chars)
		}
		linewise = true
	case "w", "W", "e", "E", "b", "B", "ge", "gE":
		if c.op == "c" && (c.key == "w" || c.key == "W") && b.kind(p, false) > 0 {
			// cw changes the current word, not the whitespace following it.
			big := c.key == "W"
			for i := 0; i < n; i++ {
				if i > 0 {
					for b.kind(p, big) == 0 {
						p++
					}
				}
				for k := b.kind(p, big); k > 0 && b.kind(p, big) == k; {
					p++
				}
			}
			break
		}
		for range n {
			next := b.word(p, c.key)
			if next == p {
				break
			}
			p = next
		}
		inclusive = strings.HasSuffix(strings.ToLower(c.key), "e")
		if (c.key == "w" || c.key == "W") && c.op != "" && p > b.end(b.p) && n == 1 {
			p = b.end(b.p)
		}
	case "f", "F", "t", "T", ";", ",":
		again := c.key == ";" || c.key == ","
		if !again {
			v.find = viFind{c.key, c.arg}
		}
		if v.find.char == "" {
			return 0, false, false, false
		}
		p, ok = b.find(v.find, n, again, c.key == ",")
		if !ok {
			return 0, false, false, false
		}
		inclusive = p >= b.p
	case "%":
		p = b.matching()
		inclusive = true
	default:
		return 0, false, false, false
	}
	return p, inclusive, linewise, p >= 0
}
