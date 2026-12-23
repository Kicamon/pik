package input

import "testing"

func TestViRemapObjectsAndRepeat(t *testing.T) {
	for _, tc := range []struct{ initial, keys, want string }{
		{"a\"b\nc\"d", "gglci\"OK\x1b", "a\"OK\"d"},
		{"ab\ncd\nef\ngh", "gg\x16jI!\x1b2j0.", "!ab\n!cd\n!ef\n!gh"},
		{"ab\ncd\nef\ngh", "gg\x16jd2j0.", "b\nd\nf\nh"},
		{"ab\ncd", "gg\x16jS《", "《a》b\n《c》d"},
		{"abcdef", "02\"ayl$\"ap", "abcdefab"},
		{"abcdef", "0\"a2yl$2\"ap", "abcdefabab"},
		{"a b c d e f g", "02d3w", "g"},
		{"one two", "0cawONE\x1b", "ONEtwo"},
		{"a \"hello\" b", "0ca\"ok\x1b", "a ok b"},
		{"a (b\n(c)) d", "ggfc2di(", "a (b\n(c)) d"}, // f never crosses a line
		{"a (b\n(c)) d", "0fc2di(", "a () d"},
		{"（我【爱】你）", "0f爱ci【好\x1b", "（我【好】你）"},
		{"这是“英文English”！", "0f英da”", "这是！"},
		{"中文abc123!下一句。", "0wdw", "中文!下一句。"},
		{"今天好。明天呢？再见！", "0)dis", "今天好。再见！"},
		{"第一个！ 第二个。", "0das", "第二个。"},
		{"first\nsecond\n\nmore\n\nlast", "gg2dap", "last"},
		{"first\nsecond\n\nmore", "gg>ip", "  first\n  second\n\nmore"},
		{"aa bb cc", "0viw\x1bgvU", "AA bb cc"},
		{"A你C\nD我F", "gg\x16jlu", "a你C\nd我F"},
		{"foo", "0ysiw《", "《foo》"},
		{"abc", "0ysiw\"rs\"", "abc"},
		{"a\nb", "ggVjS(", "(a\nb)"},
		{"ab cd ef", "0ciw好\x1bw.", "好 好 ef"},
		{"abcdef", "0x3.", "ef"},
		{"one\ntwo", "ggvl\x1bgvoYGP", "one\ntwono"},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			e := viEditor(tc.initial)
			viKeys(e, tc.keys)
			if e.Value() != tc.want {
				t.Fatalf("%q -> %q want %q", tc.initial, e.Value(), tc.want)
			}
		})
	}
}

func TestViSearchAndRegisterIsolation(t *testing.T) {
	e := viEditor("中文abc 中文abc abcd 中文abc")
	viKeys(e, "0w*")
	if got := e.Area.Column(); got != 8 {
		t.Fatalf("word search: %d", got)
	}
	viKeys(e, "n")
	if got := e.Area.Column(); got != 19 {
		t.Fatalf("whole-word search: %d", got)
	}
	viKeys(e, "N")
	if got := e.Area.Column(); got != 8 {
		t.Fatalf("reverse search: %d", got)
	}
	e.Vi.SetSearch("中文", true)
	viKeys(e, "n")
	if got := e.Area.Column(); got != 6 {
		t.Fatalf("backward search: %d", got)
	}
	viKeys(e, "viw")
	if cmd := e.ViKey("y"); cmd != nil {
		t.Fatal("internal yank requested the system clipboard")
	}
	if got := e.Vi.registers[""].text; got != "中文" {
		t.Fatal(got)
	}
	if _, ok := e.Vi.registers["+"]; ok {
		t.Fatal("internal yank overwrote +")
	}
}
