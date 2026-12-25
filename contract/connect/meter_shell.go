//purity:shell

package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"sync"

	"github.com/whisk-run/contract/run"
)

type Meter struct {
	targets map[string][]meterTarget
	limit   int
	sse     bool

	sums   *tally
	read   int64
	closed bool

	line     bytes.Buffer
	overlong bool

	pw   *io.PipeWriter
	done chan struct{}
}

type tally struct {
	mu     sync.Mutex
	values map[int]float64
}

type meterScan struct {
	targets map[string][]meterTarget
	limit   int
	state   reading
	sums    *tally
}

func NewMeter(a AI, contentType string) *Meter {
	ts := targets(a)
	sums := &tally{values: map[int]float64{}}
	sse := isEventStream(contentType)
	if sse {
		return &Meter{targets: ts, limit: deepest(ts), sums: sums, sse: true}
	}
	pr, pw := io.Pipe()
	done := make(chan struct{})
	run.Spawn(context.Background(), "meter an answer", func(context.Context) error {
		defer close(done)
		s := &meterScan{targets: ts, limit: deepest(ts), sums: sums}
		s.readJSON(pr)
		_, err := io.Copy(io.Discard, pr)
		return err
	})
	return &Meter{targets: ts, limit: deepest(ts), sums: sums, pw: pw, done: done}
}

func (m *Meter) Write(p []byte) (int, error) {
	n := len(p)
	taken := admitted(m.closed, m.read, p)
	if taken == nil {
		return n, nil
	}
	m.read += int64(len(taken))
	if m.sse {
		m.feedLines(taken)
		return n, nil
	}
	m.pipe(taken)
	return n, nil
}

func (m *Meter) pipe(taken []byte) {
	_, _ = m.pw.Write(taken)
	if meteredOut(m.read) {
		_ = m.pw.Close()
	}
}

func (m *Meter) Close() map[int]float64 {
	if !m.closed {
		m.closed = true
		m.finish()
	}
	return m.sums.snapshot()
}

func (t *tally) snapshot() map[int]float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return maps.Clone(t.values)
}

func (m *Meter) finish() {
	if m.sse {
		m.event(m.line.Bytes())
		return
	}
	_ = m.pw.Close()
	<-m.done
}

func (m *Meter) feedLines(p []byte) {
	pieces := bytes.Split(p, []byte("\n"))
	last := len(pieces) - 1
	for _, chunk := range pieces[:last] {
		m.feed(chunk)
		m.endLine()
	}
	m.feed(pieces[last])
}

func (m *Meter) feed(chunk []byte) {
	m.overlong = lineOverlong(m.overlong, m.line.Len(), len(chunk))
	if m.overlong {
		m.line = bytes.Buffer{}
		return
	}
	m.line.Write(chunk)
}

func (m *Meter) endLine() {
	m.event(m.line.Bytes())
	m.line.Reset()
	m.overlong = false
}

func (m *Meter) event(line []byte) {
	data, ok := eventData(line)
	if !ok {
		return
	}
	doc, err := decodeEvent(data)
	if err != nil {
		return
	}
	m.sums.merge(readDoc(m.targets, m.limit, nil, doc, nil))
}

func decodeEvent(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc any
	err := dec.Decode(&doc)
	return doc, err
}

func (t *tally) merge(found map[int]rankedValue) {
	values := amounts(found)
	t.mu.Lock()
	defer t.mu.Unlock()
	maps.Copy(t.values, values)
}

func (s *meterScan) readJSON(r io.Reader) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		s.take(tok)
	}
}

func (s *meterScan) take(tok json.Token) {
	state, ready := step(s.targets, s.limit, s.state, tok)
	s.state = state
	if ready != nil {
		s.sums.merge(ready)
	}
}
