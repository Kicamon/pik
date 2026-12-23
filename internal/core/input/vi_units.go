package input

import "strings"

// Units are half-open, like every other text object. Blank lines separate
// paragraphs; whitespace between sentences belongs to the outer object.
func (b viBuffer) units(paragraph bool) []viSpan {
	var spans []viSpan
	lo := -1
	finish := func(end int) {
		if lo >= 0 {
			spans = append(spans, viSpan{lo, end, paragraph})
			lo = -1
		}
	}
	for line := 0; line < len(b.chars); {
		end := b.end(line)
		i := b.first(line)
		if i == end {
			finish(max(0, line-1))
		} else if paragraph {
			if lo < 0 {
				lo = line
			}
		} else {
			for i < end {
				if lo < 0 {
					if b.kind(i, false) == 0 {
						i++
						continue
					}
					lo = i
				}
				ch := b.at(i)
				i++
				if !strings.Contains(".!?。！？", ch) {
					continue
				}
				for i < end && strings.Contains("。！？!?…）】》」』’”)]}\"'", b.at(i)) {
					i++
				}
				if i == end || b.kind(i, false) == 0 || strings.Contains("。！？", ch) {
					finish(i)
				}
			}
		}
		line = end + 1
	}
	end := len(b.chars)
	if end > 0 && b.at(end-1) == "\n" {
		end--
	}
	finish(end)
	return spans
}

func (b viBuffer) unitObject(key string, around bool, count int) (viSpan, bool) {
	paragraph := key == "p"
	units := b.units(paragraph)
	for i, u := range units {
		if b.p >= u.hi && i+1 < len(units) {
			continue
		}
		last := min(len(units)-1, i+count-1)
		u.hi = units[last].hi
		if around {
			if last+1 < len(units) {
				u.hi = units[last+1].lo
				if paragraph {
					u.hi--
				}
			} else if i > 0 {
				u.lo = units[i-1].hi
				if paragraph {
					u.lo++
				}
			}
		}
		return u, true
	}
	return viSpan{}, false
}

func (b viBuffer) unitMotion(key string, count int) int {
	paragraph := key == "{" || key == "}"
	units := b.units(paragraph)
	if key == "(" || key == "{" {
		for i := len(units) - 1; i >= 0; i-- {
			p := units[i].lo
			if paragraph {
				p = max(0, p-1)
			}
			if p < b.p {
				count--
				if count == 0 {
					return p
				}
			}
		}
		return 0
	}
	for _, unit := range units {
		p := unit.lo
		if paragraph {
			p = unit.hi + 1
		}
		if p > b.p {
			count--
			if count == 0 {
				return min(p, len(b.chars))
			}
		}
	}
	return len(b.chars)
}
