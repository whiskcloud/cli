//purity:shell

package whisk

import (
	"context"
	"slices"
)

func (c *mcpCalls) start(id string, cancel context.CancelFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel[id] = cancel
}

func (c *mcpCalls) stop(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cancel, ok := c.cancel[id]; ok {
		cancel()
		c.cancelled[id] = true
	}
}

func (c *mcpCalls) end(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cancel, id)
	was := c.cancelled[id]
	delete(c.cancelled, id)
	return was
}

func (w *tapWriter) Write(p []byte) (int, error) {
	w.tap.mu.Lock()
	defer w.tap.mu.Unlock()
	w.buf.Write(p)
	read := completeLines(slices.Concat(w.pending, p))
	w.pending = read.rest
	for _, line := range read.lines {
		w.tap.say(line)
	}
	return len(p), nil
}

func (t *lineTap) say(line string) {
	t.n = t.n + 1
	t.progress(t.n, clip(line, 500))
}
