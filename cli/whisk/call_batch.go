package whisk

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/whisk-run/cli/internal/output"
)

const callBatchParallelMax = 8

const callBatchLineMax = 32 << 20

type callBatchRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Data    json.RawMessage   `json:"data,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type callBatchItem struct {
	Line   int
	Method string
	Path   string
	Header http.Header
	Body   []byte
	Err    error
}

func parseCallBatchLine(n int, raw []byte) callBatchItem {
	it := callBatchItem{Line: n}
	var r callBatchRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		it.Err = output.New("INVALID_REQUEST", fmt.Sprintf("Line %d is not a request: %s.", n, err.Error()),
			`Write each line as {"method": "POST", "path": "/api/...", "data": {...}, "headers": {"Name": "value"}}.`, map[string]any{"line": n})
		return it
	}
	it.Method, it.Path = strings.ToUpper(r.Method), r.Path
	if !callMethods[it.Method] {
		it.Err = output.New("INVALID_REQUEST", fmt.Sprintf("Line %d: %q is not a method whisk call sends.", n, r.Method), "Use GET, POST, PUT, PATCH, DELETE, HEAD or OPTIONS.", map[string]any{"line": n, "method": r.Method})
		return it
	}
	names := make([]string, 0, len(r.Headers))
	for name := range r.Headers {
		names = append(names, name)
	}
	slices.Sort(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		lines = append(lines, name+": "+r.Headers[name])
	}
	header, err := callHeaders(lines)
	if err != nil {
		it.Err = err
		return it
	}
	it.Header = header
	if len(r.Data) == 0 || string(r.Data) == "null" {
		return it
	}
	if header.Get("Content-Type") == "" {
		header.Set("Content-Type", "application/json")
	}
	var text string
	if !isJSONType(header.Get("Content-Type")) && json.Unmarshal(r.Data, &text) == nil {
		it.Body = []byte(text)
		return it
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, r.Data); err != nil {
		it.Err = output.New("INVALID_REQUEST", fmt.Sprintf("Line %d's data is not valid JSON.", n), "Fix the JSON on that line.", map[string]any{"line": n})
		return it
	}
	it.Body = compact.Bytes()
	return it
}

func callBatchResult(it callBatchItem, a callAnswer, err error) map[string]any {
	out := map[string]any{"line": it.Line, "method": it.Method, "path": it.Path}
	if err == nil {
		out["status"] = a.Status
		out["body"] = a.bodyValue()
		if a.Truncated {
			out["truncated"] = true
		}
		if a.RequestID != "" {
			out["request_id"] = a.RequestID
		}
		return out
	}
	var e *output.Error
	if !errors.As(err, &e) {
		e = &output.Error{Code: "CLI_ERROR", Message: err.Error(), Fix: "Read the message; if it names a platform problem, retry with backoff."}
	}
	body := map[string]any{"code": e.Code, "message": e.Message, "fix": e.Fix}
	if e.Docs != "" {
		body["docs"] = e.Docs
	}
	if e.Details != nil {
		body["details"] = e.Details
	}
	out["error"] = body
	return out
}

func (s *session) readCallBatch(from string) ([]callBatchItem, error) {
	var r io.Reader
	if from == "-" {
		r = s.env.Stdin
	} else {
		path := from
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.env.Dir, path)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, output.New("INVALID_REQUEST", "The batch file could not be read: "+err.Error(), "Pass the path of a file of requests, relative to the working directory, or - for stdin.", map[string]any{"batch": from})
		}
		defer f.Close()
		r = f
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), callBatchLineMax)
	var items []callBatchItem
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		items = append(items, parseCallBatchLine(n, line))
	}
	if err := sc.Err(); err != nil {
		return nil, output.New("INVALID_REQUEST", "The batch could not be read: "+err.Error(), fmt.Sprintf("Keep each request on one line of at most %d MB.", callBatchLineMax>>20), map[string]any{"batch": from})
	}
	if len(items) == 0 {
		return nil, output.New("INVALID_REQUEST", "The batch has no requests.", `Write one request per line, such as {"method": "GET", "path": "/api/me"}.`, map[string]any{"batch": from})
	}
	return items, nil
}
