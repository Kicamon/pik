package runtime

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

var errFrameTooLarge = fmt.Errorf("Pi RPC record exceeds %d MiB", nativeFrameLimit>>20)

// ReadSlice scans only new fragments, unlike Scanner/ScanLines which rescans
// a large partial frame on every pipe read. A single-fragment result aliases
// r until its next read.
func readRPCFrame(r *bufio.Reader, limit int) ([]byte, error) {
	var buf bytes.Buffer
	var overflow []byte
	for {
		part, err := r.ReadSlice('\n')
		if err == nil {
			part = part[:len(part)-1]
		} else if err != bufio.ErrBufferFull && err != io.EOF {
			return nil, err
		}
		if overflow == nil {
			if buf.Len()+len(part) > limit {
				// Keep only the start of the envelope for request routing.
				// Drain to the delimiter so the next record stays aligned.
				buf.Write(part[:min(4096, limit-buf.Len())])
				overflow = bytes.Clone(buf.Bytes()[:min(4096, buf.Len())])
				buf = bytes.Buffer{}
			} else if buf.Len() == 0 && err != bufio.ErrBufferFull {
				if err == io.EOF && len(part) == 0 {
					return nil, io.EOF
				}
				return part, nil
			} else {
				buf.Write(part)
			}
		}
		if err != bufio.ErrBufferFull {
			if overflow != nil {
				return overflow, errFrameTooLarge
			}
			return buf.Bytes(), nil
		}
	}
}

// Pi writes the response id and type before its payload. Never infer an id
// from a nested object or fail unrelated concurrent requests.
func responseID(prefix []byte) string {
	d := json.NewDecoder(bytes.NewReader(prefix))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return ""
	}
	var id, kind string
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return ""
		}
		var value any
		switch key {
		case "id":
			value = &id
		case "type":
			value = &kind
		default:
			value = new(json.RawMessage)
		}
		if d.Decode(value) != nil {
			return ""
		}
		if id != "" && kind == "response" {
			return id
		}
	}
	return ""
}

func (c *Client) deliverReply(id string, r reply) {
	c.mu.Lock()
	ch := c.pending[id]
	c.mu.Unlock()
	select {
	case ch <- r:
	default: // Timed out, already answered, or unknown id.
	}
}
