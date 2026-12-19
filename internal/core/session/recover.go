package session

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RecoverCopy publishes an independent native session. An unclean writer
// might still have detached children: never take over its lease, edit its
// history, or infer ownership from a PID or the age of a lock.
func RecoverCopy(source string) (string, error) {
	path, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	original, err := inspectSessionFile(path, "", 0)
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !sameSessionFileVersion(info, original.info) {
		return "", errors.New("session changed before recovery")
	}

	// Verify that the exact bytes copied were validated, even if the file
	// changed in place. Only the header gets a new identity and direct parent.
	hash := sha256.New()
	r := bufio.NewReader(io.TeeReader(io.LimitReader(f, original.info.Size()+1), hash))
	line, err := readRecord(r)
	if err != nil {
		return "", err
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(line, &header); err != nil || header == nil {
		return "", errors.New("invalid recovery header")
	}
	id, err := newSessionID()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	header["id"], _ = json.Marshal(id)
	header["timestamp"], _ = json.Marshal(now.Format(time.RFC3339Nano))
	header["parentSession"], _ = json.Marshal(path)
	delete(header, "piGouiFork")

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".pik-recover-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := json.NewEncoder(tmp).Encode(header); err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, r); err != nil {
		return "", err
	}
	if !bytes.Equal(hash.Sum(nil), original.digest[:]) {
		return "", errors.New("session changed during recovery; retry with a stable source")
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := checkSessionFileVersion(path, original.info); err != nil {
		return "", err
	}
	// Publish only complete, private files. Link never replaces an existing
	// destination and the temporary name is not visible to JSONL scanners.
	stamp := strings.Replace(now.Format("2006-01-02T15-04-05.000Z"), ".", "-", 1)
	dest := filepath.Join(dir, stamp+"_"+id+".jsonl")
	if err := os.Link(tmp.Name(), dest); err != nil {
		return "", err
	}
	return dest, nil
}
