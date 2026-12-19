package runtime

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestRPCFrameFragmentationAndDrain(t *testing.T) {
	const limit = 256
	large := `{"type":"response","command":"get_entries","id":"request-1","data":"` + strings.Repeat("y", 1000) + `"}`
	for _, size := range []int{16, 128, 4096} {
		first := strings.Repeat("x", limit)
		r := bufio.NewReaderSize(strings.NewReader(first+"\n"+large+"\nnext\r\nlast"), size)
		if got, err := readRPCFrame(r, limit); err != nil || string(got) != first {
			t.Fatalf("fragmented record size %d: %v", size, err)
		}
		if got, err := readRPCFrame(r, limit); err != errFrameTooLarge || responseID(got) != "request-1" {
			t.Fatalf("large reply not attributed: %q %v", got, err)
		}
		for _, want := range []string{"next\r", "last"} {
			if got, err := readRPCFrame(r, limit); err != nil || string(got) != want {
				t.Fatalf("framing lost after drain: %q %v", got, err)
			}
		}
		if _, err := readRPCFrame(r, limit); err != io.EOF {
			t.Fatal(err)
		}
	}
	for _, prefix := range []string{
		`{"id":"prompt","type":"message_end","data":{"type":"response"}}`,
		`{"type":"response","data":{"id":"nested"}`,
		`{"id":"unknown"`,
	} {
		if got := responseID([]byte(prefix)); got != "" {
			t.Fatalf("unrelated response id: %q", got)
		}
	}
}

func TestRPCFrameOversizeIsRequestLocal(t *testing.T) {
	large := strings.Repeat("x", 1024)
	frames := strings.Join([]string{
		`{"id":"a","type":"response","data":"` + large + `"}`,
		`{"type":"agent_end","messages":["` + large + `"]}`,
		`{"type":"agent_settled"}`,
		`{"id":"b","type":"response","success":true,"data":"ok"}`,
	}, "\n")
	a, b := make(chan reply, 1), make(chan reply, 1)
	c := &Client{incoming: make(chan Event, 4), pending: map[string]chan reply{"a": a, "b": b}}
	if err := c.readFrames(bufio.NewReaderSize(strings.NewReader(frames), 32), 128); err != io.EOF {
		t.Fatal(err)
	}
	if len(a) != 1 || (<-a).err != errFrameTooLarge || len(b) != 1 || string((<-b).data) != `"ok"` {
		t.Fatal("oversized response lost or attributed to another request")
	}
	if len(c.incoming) != 2 || (<-c.incoming).Err != errFrameTooLarge || string((<-c.incoming).Data) != `{"type":"agent_settled"}` {
		t.Fatal("oversized event obscured a later lifecycle event")
	}
}

func TestRPCFrameHandlesOver64MiB(t *testing.T) {
	if testing.Short() {
		t.Skip("large legacy RPC frame")
	}
	const size = 65 << 20
	// Deliver the payload in pipe-sized fragments without building another
	// large fixture string or requiring a real Pi process.
	block := bytes.Repeat([]byte{'x'}, 8192)
	chunks := make([]io.Reader, 0, size/len(block)+1)
	for range size / len(block) {
		chunks = append(chunks, bytes.NewReader(block))
	}
	chunks = append(chunks, strings.NewReader("\n"))
	got, err := readRPCFrame(bufio.NewReaderSize(io.MultiReader(chunks...), 64<<10), nativeFrameLimit)
	if err != nil || len(got) != size || got[size-1] != 'x' {
		t.Fatalf("history frame size=%d err=%v", len(got), err)
	}
}
