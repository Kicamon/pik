package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const ActivityWeeks = 16

// Activity contains only display counters. Dates are local calendar dates
// represented at UTC midnight so the grid never shifts at a DST boundary.
type Activity struct {
	Today                                    time.Time
	Turns                                    [ActivityWeeks * 7]int // index 0 is today, then yesterday, ...
	TodaySessions, TodayProjects, TodayTools int
	Models, Projects                         map[string]int // assistant responses and user turns, last 7 days
	Tokens                                   Stats
	HasUsage, Partial                        bool
}

func calendarDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

type activityDay struct {
	turns, tools int
	models       map[string]int
	tokens       Stats
	hasUsage     bool
}
type activityLog struct {
	info    os.FileInfo
	project string
	days    map[time.Time]*activityDay
	partial bool
}

// Only unchanged, stable files are reusable. Build a new map on each pass so
// deletion and rename are reflected without mutating a published snapshot.
type ActivityCache struct {
	date  time.Time
	files map[string]activityLog
}

func (cache ActivityCache) Refresh(ctx context.Context, agentDir string, now time.Time) (Activity, ActivityCache, error) {
	a := Activity{Today: calendarDate(now), Models: map[string]int{}, Projects: map[string]int{}}
	next := ActivityCache{date: a.Today, files: map[string]activityLog{}}
	todayProjects := map[string]bool{}
	err := walkSessionFiles(filepath.Join(agentDir, "sessions"), func(path string, f *os.File, info os.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		log, ok := cache.files[path]
		if !ok || cache.date != a.Today || !sameSessionFileVersion(info, log.info) {
			log = scanActivity(ctx, f, now)
			if err := ctx.Err(); err != nil {
				return err
			}
			if checkSessionFileVersion(path, info) != nil {
				a.Partial = true
				return nil
			}
			log.info = info
		}
		next.files[path] = log
		a.Partial = a.Partial || log.partial
		for date, d := range log.days {
			age := int(a.Today.Sub(date) / (24 * time.Hour))
			if age < 0 || age >= len(a.Turns) {
				continue
			}
			a.Turns[age] += d.turns
			if age == 0 {
				a.TodaySessions++
				a.TodayTools += d.tools
				if log.project != "" {
					todayProjects[log.project] = true
				}
			}
			if age >= 7 {
				continue
			}
			if d.turns > 0 && log.project != "" {
				a.Projects[log.project] += d.turns
			}
			for name, n := range d.models {
				a.Models[name] += n
			}
			a.HasUsage = a.HasUsage || d.hasUsage
			a.Tokens.Input += d.tokens.Input
			a.Tokens.Output += d.tokens.Output
			a.Tokens.CacheRead += d.tokens.CacheRead
			a.Tokens.CacheWrite += d.tokens.CacheWrite
		}
		return nil
	})
	a.TodayProjects = len(todayProjects)
	return a, next, err
}

func scanActivity(ctx context.Context, f *os.File, now time.Time) activityLog {
	log := activityLog{days: map[time.Time]*activityDay{}}
	scanner := bufio.NewScanner(f)
	// Large base64 tool results are not materialized as messages. Keep a
	// bounded reader even for damaged JSONL and signal incomplete totals.
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	var header struct {
		Type, ID, Cwd, ParentSession string
		Timestamp                    time.Time
	}
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &header) != nil || header.Type != "session" || header.ID == "" {
		log.partial = true
		return log
	}
	log.project = header.Cwd
	today := calendarDate(now)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return log
		}
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var entry struct {
			Type      string
			Timestamp time.Time
			Usage     json.RawMessage
			Message   struct {
				previewMessage
				Timestamp int64
			}
		}
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			log.partial = true
			continue
		}
		msg := entry.Message
		stamp := entry.Timestamp
		if stamp.IsZero() && msg.Timestamp > 0 {
			stamp = time.UnixMilli(msg.Timestamp)
		}
		// A fork copies the parent's earlier entries with original timestamps.
		if header.ParentSession != "" && stamp.Before(header.Timestamp) {
			continue
		}
		day := calendarDate(stamp.In(now.Location()))
		age := int(today.Sub(day) / (24 * time.Hour))
		if age < 0 || age >= ActivityWeeks*7 {
			continue
		}
		switch entry.Type {
		case "message":
			if msg.Role != "user" && msg.Role != "assistant" {
				continue
			}
		case "usage", "compaction", "branch_summary":
			if len(entry.Usage) == 0 {
				continue
			}
		default:
			continue
		}
		d := log.days[day]
		if d == nil {
			d = &activityDay{}
			log.days[day] = d
		}
		if msg.Role == "user" {
			d.turns++
			continue
		}
		if age >= 7 {
			continue
		}
		if msg.Role == "assistant" {
			for _, part := range msg.Content {
				if part.Type == "toolCall" {
					d.tools++
				}
			}
			if msg.Model != "" {
				if d.models == nil {
					d.models = map[string]int{}
				}
				d.models[msg.Model]++
			}
			entry.Usage = msg.Usage
		}
		if u := parsePreviewUsage(entry.Usage); u != nil {
			d.hasUsage = true
			addPreviewUsage(&d.tokens, u)
		}
	}
	if scanner.Err() != nil {
		log.partial = true
	}
	return log
}
