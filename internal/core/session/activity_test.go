package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestActivityLocalDatesUsageCacheAndForks(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sessions", "--project--")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, zone)
	path := filepath.Join(dir, "one.jsonl")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const body = `{"type":"session","id":"one","cwd":"/项目"}
{"type":"message","timestamp":"2025-12-25T10:00:00Z","message":{"role":"user"}}
{"type":"message","timestamp":"2025-12-25T10:00:00Z","message":{"role":"assistant","model":"old","usage":{"input":100}}}
{"type":"message","timestamp":"2025-12-31T15:59:59Z","message":{"role":"user"}}
{"type":"message","timestamp":"2025-12-31T16:00:00Z","message":{"role":"user"}}
{"type":"message","timestamp":"2025-12-31T18:00:00Z","message":{"role":"assistant","model":"model-a","content":[{"type":"text","text":"abc"},{"type":"toolCall"}],"usage":{"input":10,"output":20,"cacheRead":40}}}
{"type":"message","timestamp":"2025-12-31T18:01:00Z","message":{"role":"toolResult"}}
{"type":"usage","timestamp":"2025-12-31T18:02:00Z","usage":{"cacheWrite":77}}
{"type":"compaction","timestamp":"2025-12-31T18:03:00Z","usage":{"output":8}}
`
	write(path, body)
	if err := os.Symlink(path, filepath.Join(dir, "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, "two.jsonl"), `{"type":"session","id":"two","timestamp":"2026-01-01T01:22:00Z","cwd":"/项目","parentSession":"one.jsonl"}
{"type":"message","timestamp":"2025-12-31T16:00:00Z","message":{"role":"user"}}
{"type":"message","timestamp":"2026-01-01T01:23:00Z","message":{"role":"user"}}`)
	var cache ActivityCache
	scan := func() Activity {
		t.Helper()
		a, next, err := cache.Refresh(context.Background(), root, now)
		if err != nil {
			t.Fatal(err)
		}
		cache = next
		return a
	}
	for range 2 {
		a := scan()
		if a.Partial || a.TodaySessions != 2 || a.TodayProjects != 1 || a.TodayTools != 1 || a.Turns[0] != 2 || a.Turns[1] != 1 || a.Turns[7] != 1 || a.Projects["/项目"] != 3 || a.Models["model-a"] != 1 || len(a.Models) != 1 || !a.HasUsage || a.Tokens.Input != 10 || a.Tokens.Output != 28 || a.Tokens.CacheRead != 40 || a.Tokens.CacheWrite != 77 {
			t.Fatalf("bad counters: %+v", a)
		}
	}
	write(path, body+`{"type":`)
	if a := scan(); !a.Partial || a.TodayTools != 1 {
		t.Fatal("broken tail hid complete records")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if a := scan(); a.Partial || a.TodaySessions != 1 || a.HasUsage {
		t.Fatal("removed log still counted")
	}
	now = now.AddDate(0, 0, 1)
	if a := scan(); a.Turns[0] != 0 || a.Turns[1] != 1 {
		t.Fatal("stale totals across midnight")
	}
}
