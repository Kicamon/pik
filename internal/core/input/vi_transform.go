package input

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A draft has no file type. Use shell-style line comments while leaving
// whitespace-only lines and each line's original indentation untouched.
func viComment(text string) string {
	lines := strings.Split(text, "\n")
	remove := true
	for _, line := range lines {
		body := strings.TrimLeftFunc(line, unicode.IsSpace)
		if body != "" && !strings.HasPrefix(body, "#") {
			remove = false
			break
		}
	}
	for i, line := range lines {
		body := strings.TrimLeftFunc(line, unicode.IsSpace)
		if body == "" {
			continue
		}
		indent := line[:len(line)-len(body)]
		if remove {
			lines[i] = indent + strings.TrimPrefix(body[1:], " ")
		} else {
			lines[i] = indent + "# " + body
		}
	}
	return strings.Join(lines, "\n")
}

func viSurround(key string) (string, string) {
	switch key {
	case "b":
		key = "("
	case "B":
		key = "{"
	}
	for open, close := range viPairs {
		if key == open || key == close {
			return open, close
		}
	}
	return key, key
}

var viSwitch = regexp.MustCompile(`(?i)\b(true|false|yes|no|on|off)\b|-?[0-9]+`)

// Find the token containing the cursor, or the first one to its right on
// this line. Preserve leading zeros and the case of boolean keywords.
func (m *Editor) viIncrement(b viBuffer, delta int) {
	start := b.start(b.p)
	line := strings.Join(b.chars[start:b.end(b.p)], "")
	pos := len(strings.Join(b.chars[start:b.p], ""))
	for _, pair := range viSwitch.FindAllStringIndex(line, -1) {
		lo, hi := pair[0], pair[1]
		if hi <= pos {
			continue
		}
		old := line[lo:hi]
		next := map[string]string{"true": "false", "false": "true", "yes": "no", "no": "yes", "on": "off", "off": "on"}[strings.ToLower(old)]
		if next != "" {
			if delta%2 == 0 {
				return
			}
			if old == strings.ToUpper(old) {
				next = strings.ToUpper(next)
			} else if old[0] >= 'A' && old[0] <= 'Z' {
				next = strings.ToUpper(next[:1]) + next[1:]
			}
		} else {
			n, err := strconv.ParseInt(old, 10, 64)
			if err != nil || delta > 0 && n > math.MaxInt64-int64(delta) || delta < 0 && n < math.MinInt64-int64(delta) {
				return
			}
			next = strconv.FormatInt(n+int64(delta), 10)
			digits := strings.TrimPrefix(old, "-")
			if strings.HasPrefix(digits, "0") {
				abs := strings.TrimPrefix(next, "-")
				if pad := len(digits) - len(abs); pad > 0 {
					next = next[:len(next)-len(abs)] + strings.Repeat("0", pad) + abs
				}
			}
		}
		runes := []rune(m.Value())
		from := b.off[start] + utf8.RuneCountInString(line[:lo])
		value := string(runes[:from]) + next + string(runes[from+len(old):])
		m.viRestore(piSnapshotAt(value, from+len(next)-1))
		return
	}
}
