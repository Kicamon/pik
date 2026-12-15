package input

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"
)

func viEditor(text string) *Editor {
	e := New()
	e.Area.Focus()
	e.SetValue(text)
	e.Resize(32, 4)
	e.ViKey("esc")
	return &e
}
func viKeys(e *Editor, keys string) {
	g := uniseg.NewGraphemes(keys)
	for g.Next() {
		switch {
		case g.Str() == "\x1b":
			e.ViKey("esc")
		case g.Str() == "\x16":
			e.ViKey("ctrl+v")
		case g.Str() == "\x01":
			e.ViKey("ctrl+a")
		case g.Str() == "\x18":
			e.ViKey("ctrl+x")
		case g.Str() == "\x12":
			e.ViKey("ctrl+r")
		case e.Vi.Mode == Insert && e.Vi.Pending() == "":
			e.TrackViInsert()
			e.Update("", tea.KeyPressMsg{Text: g.Str()})
		default:
			e.ViKey(g.Str())
		}
		e.Resize(32, 4)
	}
}
func TestViCommands(t *testing.T) {
	for _, tc := range []struct{ text, keys, want string }{
		{"one two three four five", "02d2w", "five"},
		{"1\n2\n3", "ggdj", "3"},
		{"1\n2\n3", "dk", "1"},
		{"1\n2\n3", "ddp", "1\n2\n3"},
		{"1\n2\n3", "gg2cc好\x1b", "好\n3"},
		{"1\n2\n3", "ggyyGP", "1\n2\n1\n3"},
		{"a\nb\nc", "ggVjd", "c"},
		{"abc", "0xp", "bac"},
		{"abc", "0ylp", "aabc"},
		{"abc", "0\"ayl$\"ap", "abca"},
		{"foo.bar_baz", "0dw", ".bar_baz"},
		{"ab cd ef", "0cw好\x1bw.", "好 好 ef"},
		{"ab cd ef", "0cw好\x1bu", "ab cd ef"},
		{"abc", "02x.u\x12", ""},
		{"abcdef", "0lR新好\x1b", "a新好def"},
		{"abcdef", "02r好", "好好cdef"},
		{"a(我(b)c)d", "0fbdi(", "a(我()c)d"},
		{"foo '测试' end", "0ci'好\x1b", "foo '好' end"},
		{"a \"b\\\"c\" end", "0da\"", "a  end"},
		{"a(b(c)d)e", "0ld%", "ae"},
		{"abcdxyz", "0dtx", "xyz"},
		{"a-b-c-d", "0f-;r!", "a-b!c-d"},
		{"a-b-c-d", "0t-;r!", "a-!-c-d"},
		{"  你好 abc", "HwviwcOK\x1b", "  OK abc"},
		{"  abc", "Hx", " abc"},
		{"  abc", "I>\x1b", ">  abc"},
		{"abc\ndef", "ggGx", "abc\nde"},
		{"abc", "0 x", "ac"},
		{"  你好 abc", "0wveYLP", "  你好 ab你好c"},
		{"abc", "0vlu", "abc"},
		{"abc", "0vllU", "ABC"},
		{"你e\u0301👨‍👩‍👧‍👦x", "0l2x", "你x"},
		{"1\n2\n3", "ggodraft\x1bu", "1\n2\n3"},
		{"a\n  b", "gggJ", "a b"},
		{"<++> / <++>", "  你好\x1b", "你好 / <++>"},
		{"abc", "03i!\x1b", "!!!abc"},
		{"x", "0i🙂\x1bl.", "🙂🙂x"},
		{"", "ix\x1bu", ""},
		{"abc", "0d\x1blx", "ac"},
		{"ab cd", "0ysiw)", "(ab) cd"},
		{"ab\ncd\nef", "gg\x162jI好\x1b", "好ab\n好cd\n好ef"},
		{"ab\ncd\nef", "gg\x162jA好\x1b", "a好b\nc好d\ne好f"},
		{"ab\ncd\nef", "gg\x162jc好\x1b", "好b\n好d\n好f"},
		{"ab\ncd\nef", "gg\x162jI好\x1bu", "ab\ncd\nef"},
		{"ab\ncd\nef", "gg\x162jyP", "aab\nccd\neef"},
		{"你a\n好b", "gg\x16jd", "a\nb"},
		{"ab cd", "0yss]", "[ab cd]"},
		{"ab cd", "0viwS\"", "\"ab\" cd"},
		{"(ab) cd", "0cs)'", "'ab' cd"},
		{"a\"bb\" cd", "0ds\"", "abb cd"},
		{"ab cd", "0gUiw", "AB cd"},
		{"ab cd", "0guw", "ab cd"},
		{"abcde", "0vld.", "e"},
		{"123 456", "03\x01", "126 456"},
		{"值=003 开关=TRUE", "0\x18w\x01", "值=002 开关=FALSE"},
		{"abc", "0\"ayll\"Ayl$\"ap", "abcab"},
		{"abc", "0ylx\"0p", "bac"},
		{"abc", "0ylA\x120\x1b", "abca"},
		{"abc", "0\"aylA\x12a\x1bu", "abc"},
		{"abc", "0ylA\x12\x1bz\x1b", "abcz"},
		{"  你好\n\nworld", "ggVG cc", "  # 你好\n\n# world"},
		{"a\n b", "gg2 cc.", "a\n b"},
		{"ab\ncd", "gg\x16jy2P", "aaab\ncccd"},
		{"a\nb\nc", "ggdddd\"2p", "c\na"},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			e := viEditor(tc.text)
			viKeys(e, tc.keys)
			if got := e.Value(); got != tc.want {
				t.Fatalf("%q %q: got %q, want %q, mode %v, col %d", tc.text, tc.keys, got, tc.want, e.Vi.Mode, e.Area.Column())
			}
		})
	}
}
func TestViVisualHighlightAndSoftWrap(t *testing.T) {
	e := viEditor("你好世界")
	viKeys(e, "0vl")
	if got := e.Area.SelectedText(); got != "你好" {
		t.Fatalf("selection: %q", got)
	}
	viKeys(e, "d")
	if e.Value() != "世界" || e.Area.HasSelection() {
		t.Fatal(e.Value())
	}
	line := strings.Repeat("abc ", 32)
	e = viEditor(line + "\n目标行\n下一行")
	viKeys(e, "ggj")
	if e.Area.Line() != 0 || e.Area.LineInfo().RowOffset != 1 {
		t.Fatal("j skipped a wrapped line")
	}
	viKeys(e, "2ggI!\x1b")
	if e.Value() != line+"\n!目标行\n下一行" {
		t.Fatalf("wrapped edit: %q", e.Value())
	}
	viKeys(e, "ggVGd")
	if e.Value() != "" {
		t.Fatal("selection did not span viewport")
	}
}
func TestViPasteIsLiteralAndUndoable(t *testing.T) {
	e := viEditor("ab")
	viKeys(e, "0v")
	e.PasteVi("WQ\n你")
	if e.Value() != "WQ\n你b" || e.Vi.Mode != Normal {
		t.Fatal(e.Value())
	}
	viKeys(e, "u")
	if e.Value() != "ab" {
		t.Fatal(e.Value())
	}
}
