package runtime

import (
	"bytes"
	"sync"
)

// Capped keeps the first Max bytes written to it and counts the rest, so a sandbox can't exhaust the runner's memory
// by printing.
type Capped struct {
	Max       int
	mu        sync.Mutex
	buf       bytes.Buffer
	Truncated int64
}

// Write implements io.Writer. It never fails, so the writer process never sees EPIPE from envfarm.
func (c *Capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	room := c.Max - c.buf.Len()
	if room >= len(p) {
		c.buf.Write(p)
		return len(p), nil
	}
	if room > 0 {
		c.buf.Write(p[:room])
	}
	c.Truncated += int64(len(p) - max(room, 0))
	return len(p), nil
}

// Bytes returns what was kept.
func (c *Capped) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf.Bytes()...)
}

// Tail keeps the last Max bytes written to it: for output whose end matters, such as a grader's score line.
type Tail struct {
	Max     int
	mu      sync.Mutex
	buf     []byte
	Dropped int64
}

// Write implements io.Writer. It never fails.
func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.Max; over > 0 {
		t.Dropped += int64(over)
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

// Bytes returns what was kept.
func (t *Tail) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}
