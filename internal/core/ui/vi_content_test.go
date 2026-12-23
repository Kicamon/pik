package ui

import (
	"strings"
	"testing"

	"pi-goui/internal/core/render"
	"pi-goui/internal/core/session"
)

func TestViCopySoftWraps(t *testing.T) {
	m := testModel(t, "")
	for _, text := range []string{
		"first line\nsecond line",
		"two  spaces  then     three words",
		"first line\n  indented line\nthird line",
		"  code := 5  \n    next()\n\n  done()",
		"  leading text and trailing spaces   ",
		"one two three four five six seven eight nine ten eleven",
		strings.Repeat("你好é👨‍👩‍👧‍👦", 14),
		"longlonglonglonglonglonglonglongline\n\nsecond",
		"  indented_code_here := \"hello world\"\n  next()",
	} {
		src := text
		if strings.Contains(text, "code") {
			src = "```go\n" + text + "\n```"
		}
		doc := render.Transcript([]session.Item{{ID: "test", Role: "assistant", Text: src}}, m.cfg.Theme, render.Options{Width: 24})
		s := transcriptSelection{document: doc.DocumentRows, moved: true, linewise: true, end: textPoint{line: doc.LineCount() - 1}}
		if got := s.text(); got != text {
			t.Errorf("got %q want %q", got, text)
		}
	}
}
