package frame

import (
	"github.com/charmbracelet/x/ansi"
	"pi-goui/internal/core/config"
	"regexp"
	"strings"
	"testing"
)

func TestThemeFramePresets(t *testing.T) {
	kinds := []string{"user", "assistant", "tool", "worker", "input", "system", "sidebar", "popup", "codemode", "error"}
	seenThemes := map[string]bool{}
	for _, name := range config.ThemeNames() {
		theme, err := config.LoadTheme(t.TempDir(), name)
		if err != nil {
			t.Fatal(err)
		}
		seenRoles := map[string]string{}
		var signature string
		for _, kind := range kinds {
			rows := Box(kind, []string{"content", "body"}, 40, theme)
			key := rows[0] + rows[len(rows)-1]
			// The pi-goui Gruvbox palette deliberately pairs these roles.
			shared := ""
			if name == "gruvbox" {
				shared = map[string]string{"popup": "system", "codemode": "worker"}[kind]
			}
			if got := seenRoles[key]; got != shared {
				t.Fatalf("%s %s shares a border with %q, want %q", name, kind, got, shared)
			}
			seenRoles[key] = kind
			signature += key
			for _, row := range rows {
				if ansi.StringWidth(row) != 40 || strings.Contains(row, "[48;") {
					t.Fatal("gradient changed geometry/background")
				}
			}
		}
		if seenThemes[signature] {
			t.Fatalf("%s reuses another theme's presets", name)
		}
		seenThemes[signature] = true
	}
}

func TestFrameGradientVariesAcrossBothAxes(t *testing.T) {
	colors := regexp.MustCompile(`\x1b\[38;2;[0-9;]+m`)
	for _, kind := range []string{"user", "assistant", "system", "input", "sidebar"} {
		t.Run(kind, func(t *testing.T) {
			rows := Box(kind, make([]string, 10), 30)
			top, left := map[string]bool{}, map[string]bool{}
			for _, color := range colors.FindAllString(rows[0], -1) {
				top[color] = true
			}
			for _, row := range rows {
				left[colors.FindString(row)] = true
				if ansi.StringWidth(row) != 30 || strings.Contains(row, "[48;") || strings.Contains(row, "[0m") {
					t.Fatal("gradient changed geometry or introduced a background/reset")
				}
			}
			if len(top) < 20 || len(left) < 8 {
				t.Fatalf("edge colors are not continuous: horizontal=%d vertical=%d", len(top), len(left))
			}
		})
	}
}
