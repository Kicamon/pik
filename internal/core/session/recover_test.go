package session

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverCopyPreservesOriginalAndFullTree(t *testing.T) {
	source, original := mutationFixture(t)
	original = append(original, []byte(`{"type":"custom","id":"other","parentId":"root","customType":"fixture","data":{"opaque":123}}`+"\n"+
		`{"type":"message","id":"last","parentId":"root","message":{"role":"toolResult","content":[]}}`+"\n")...)
	if err := os.WriteFile(source, original, 0600); err != nil {
		t.Fatal(err)
	}
	dest, err := RecoverCopy(source)
	if err != nil {
		t.Fatal(err)
	}
	header, err := ReadHeader(dest, "")
	if err != nil || header.ParentSession != source || header.Cwd != "/tmp" || header.ID == "test-id" || header.ID == "" {
		t.Fatalf("recovered identity: %+v: %v", header, err)
	}
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm() != 0600 || filepath.Dir(dest) != filepath.Dir(source) {
		t.Fatalf("expected a private sibling: %s %v", dest, err)
	}
	before, _ := os.ReadFile(source)
	copyData, _ := os.ReadFile(dest)
	_, records, _ := bytes.Cut(original, []byte{'\n'})
	_, recovered, _ := bytes.Cut(copyData, []byte{'\n'})
	if !bytes.Equal(original, before) || !bytes.Equal(records, recovered) {
		t.Fatal("source or native history bytes changed")
	}
	if _, err := InspectMutationFile(dest, header.ID); err != nil {
		t.Fatal(err)
	}
	if unfinished, err := UnfinishedFile(dest); err != nil || !unfinished {
		t.Fatal("recovery must not synthesize an answer to the interrupted turn")
	}
}

func TestRecoverCopyRejectsDamageAndAliases(t *testing.T) {
	for _, bad := range []string{
		`{"type":"message"`,
		`{"type":"custom","id":"bad","parentId":"missing"}` + "\n",
		`{"type":"message","id":"root"}` + "\n",
	} {
		source, before := mutationFixture(t)
		before = append(before, bad...)
		if err := os.WriteFile(source, before, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := RecoverCopy(source); err == nil {
			t.Fatal("published a damaged session")
		}
		after, _ := os.ReadFile(source)
		files, _ := os.ReadDir(filepath.Dir(source))
		if !bytes.Equal(before, after) || len(files) != 1 {
			t.Fatal("failed recovery wrote files")
		}
	}
	source, _ := mutationFixture(t)
	link := filepath.Join(t.TempDir(), "alias.jsonl")
	if err := os.Symlink(source, link); err != nil {
		t.Skip(err)
	}
	if _, err := RecoverCopy(link); err == nil {
		t.Fatal("recovery followed a symlink")
	}
}

func TestEntryPrefixUsesLiveLeafAndTail(t *testing.T) {
	path, content := mutationFixture(t)
	if _, err := ReadEntryPrefix(path, "wrong"); err == nil {
		t.Fatal("read prefix for a different session")
	}
	if err := os.WriteFile(path, append(content, []byte(`{"type":"custom","id":"disk","parentId":"root"}`+"\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		delta, leaf string
		n           int
	}{
		{`{"entries":[],"leafId":"root"}`, "root", 2},
		{`{"entries":[],"leafId":null}`, "", 2},
		{`{"entries":[{"type":"custom","id":"live","parentId":"root"}],"leafId":"live"}`, "live", 3},
		{`{"entries":[{"type":"custom","id":"root"},{"type":"custom","id":"disk"}],"leafId":"disk"}`, "disk", 2},
	} {
		prefix, err := ReadEntryPrefix(path, "test-id")
		if err != nil || prefix.Cursor != "disk" {
			t.Fatalf("cursor=%q: %v", prefix.Cursor, err)
		}
		merged, err := prefix.WithTail(json.RawMessage(tc.delta))
		if err != nil {
			t.Fatal(err)
		}
		var snapshot struct {
			Entries []entry
			LeafID  string
		}
		if json.Unmarshal(merged, &snapshot) != nil || snapshot.LeafID != tc.leaf || len(snapshot.Entries) != tc.n {
			t.Fatalf("wrong live tree: %s", merged)
		}
		var state State
		if err := state.LoadEntries(merged); err != nil || state.leaf != tc.leaf {
			t.Fatalf("load: %q %v", state.leaf, err)
		}
	}
}
