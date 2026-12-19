package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// EntryPrefix holds the append-ordered records, including inactive branches.
// Cursor is the last persisted entry, not necessarily Pi's current leaf.
type EntryPrefix struct {
	Cursor string
	raw    []byte
}

func ReadEntryPrefix(path, expectedID string) (EntryPrefix, error) {
	h, f, r, info, err := openPreview(path)
	if err != nil {
		return EntryPrefix{}, err
	}
	defer f.Close()
	if h.ID != expectedID {
		return EntryPrefix{}, errors.New("session identity changed before history refresh")
	}
	p, err := readEntryPrefix(r, path, info.Size())
	if err != nil {
		return EntryPrefix{}, err
	}
	return p, checkSessionFileVersion(path, info)
}

// Construct one RPC envelope directly from validated records. Reuse the line
// buffer rather than retaining a second copy of every image until Marshal.
func readEntryPrefix(r *bufio.Reader, path string, size int64) (EntryPrefix, error) {
	p := EntryPrefix{raw: make([]byte, 0, min(size, 128<<20)+128)}
	p.raw = append(p.raw, `{"entries":[`...)
	var row []byte
	for line := 1; ; line++ {
		var err error
		row, err = readRecordInto(r, row[:0])
		if err != nil && !errors.Is(err, io.EOF) {
			return EntryPrefix{}, err
		}
		if raw := bytes.TrimSpace(row); len(raw) != 0 {
			var e struct{ Type, ID string }
			if parseErr := json.Unmarshal(raw, &e); parseErr != nil {
				if errors.Is(err, io.EOF) && strings.Contains(parseErr.Error(), "unexpected end") {
					break // A partially appended entry is not a valid cursor.
				}
				return EntryPrefix{}, fmt.Errorf("%s:%d: %w", path, line, parseErr)
			}
			if e.Type != "session" {
				p.raw = append(p.raw, raw...)
				p.raw = append(p.raw, ',')
				if e.ID != "" {
					p.Cursor = e.ID
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	return p, nil
}

func (p EntryPrefix) finish(leaf json.RawMessage) json.RawMessage {
	out := bytes.TrimSuffix(p.raw, []byte{','})
	out = append(out, `],"leafId":`...)
	out = append(out, leaf...)
	return append(out, '}')
}

// WithTail consumes the prefix once. Even when there are no new entries, the
// live leaf can have moved to a different branch or back to the root (null).
func (p EntryPrefix) WithTail(raw json.RawMessage) (json.RawMessage, error) {
	var delta struct {
		Entries []json.RawMessage
		LeafID  json.RawMessage
	}
	if err := json.Unmarshal(raw, &delta); err != nil {
		return nil, err
	}
	if delta.Entries == nil || len(delta.LeafID) == 0 {
		return nil, errors.New("missing incremental session entries or leafId")
	}
	for _, row := range delta.Entries {
		var e struct{ ID string }
		if err := json.Unmarshal(row, &e); err != nil {
			return nil, err
		}
		if e.ID == p.Cursor {
			// Older endpoints can ignore since and return the complete tree.
			return raw, nil
		}
		p.raw = append(p.raw, row...)
		p.raw = append(p.raw, ',')
	}
	return p.finish(delta.LeafID), nil
}
