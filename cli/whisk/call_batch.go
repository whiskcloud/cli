package whisk

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/samber/lo"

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

type batchData struct {
	text    string
	isText  bool
	compact []byte
	err     error
}

func batchItemOf(n int, r callBatchRequest, decodeErr error, data batchData) callBatchItem {
	if decodeErr != nil {
		return callBatchItem{Line: n, Err: output.New("INVALID_REQUEST", fmt.Sprintf("Line %d is not a request: %s.", n, decodeErr.Error()),
			`Write each line as {"method": "POST", "path": "/api/...", "data": {...}, "headers": {"Name": "value"}}.`, map[string]any{"line": n})}
	}
	it := callBatchItem{Line: n, Method: strings.ToUpper(r.Method), Path: r.Path}
	if !callMethods[it.Method] {
		return it.failed(output.New("INVALID_REQUEST", fmt.Sprintf("Line %d: %q is not a method whisk call sends.", n, r.Method), "Use GET, POST, PUT, PATCH, DELETE, HEAD or OPTIONS.", map[string]any{"line": n, "method": r.Method}))
	}
	header, err := callHeaders(lo.Map(slices.Sorted(maps.Keys(r.Headers)), func(name string, _ int) string { return name + ": " + r.Headers[name] }))
	if err != nil {
		return it.failed(err)
	}
	if len(r.Data) == 0 || string(r.Data) == "null" {
		return it.with(header, nil)
	}
	typed := lo.Ternary(header.Get("Content-Type") == "", http.Header(lo.Assign(header, map[string][]string{"Content-Type": {"application/json"}})), header)
	if !isJSONType(typed.Get("Content-Type")) && data.isText {
		return it.with(typed, []byte(data.text))
	}
	if data.err != nil {
		return it.with(typed, nil).failed(output.New("INVALID_REQUEST", fmt.Sprintf("Line %d's data is not valid JSON.", n), "Fix the JSON on that line.", map[string]any{"line": n}))
	}
	return it.with(typed, data.compact)
}

func (it callBatchItem) failed(err error) callBatchItem {
	return callBatchItem{Line: it.Line, Method: it.Method, Path: it.Path, Header: it.Header, Body: it.Body, Err: err}
}

func (it callBatchItem) with(header http.Header, body []byte) callBatchItem {
	return callBatchItem{Line: it.Line, Method: it.Method, Path: it.Path, Header: header, Body: body}
}

func batchResultOf(it callBatchItem, a callAnswer, err error, known *output.Error) map[string]any {
	out := map[string]any{"line": it.Line, "method": it.Method, "path": it.Path}
	if err == nil {
		return lo.Assign(out, map[string]any{"status": a.Status, "body": a.bodyValue()},
			lo.Ternary(a.Truncated, map[string]any{"truncated": true}, nil), filled("request_id", a.RequestID))
	}
	e := cmp.Or(known, &output.Error{Code: "CLI_ERROR", Message: err.Error(), Fix: "Read the message; if it names a platform problem, retry with backoff."})
	body := lo.Assign(map[string]any{"code": e.Code, "message": e.Message, "fix": e.Fix}, filled("docs", e.Docs),
		lo.Ternary(e.Details != nil, map[string]any{"details": e.Details}, nil))
	return lo.Assign(out, map[string]any{"error": body})
}

func unreadableBatchFile(from string, err error) error {
	return output.New("INVALID_REQUEST", "The batch file could not be read: "+err.Error(), "Pass the path of a file of requests, relative to the working directory, or - for stdin.", map[string]any{"batch": from})
}

func readBatch(from string, lines []callBatchItem, scanErr error) ([]callBatchItem, error) {
	if scanErr != nil {
		return nil, output.New("INVALID_REQUEST", "The batch could not be read: "+scanErr.Error(), fmt.Sprintf("Keep each request on one line of at most %d MB.", callBatchLineMax>>20), map[string]any{"batch": from})
	}
	items := lo.Filter(lines, func(it callBatchItem, _ int) bool { return it.Line != 0 })
	if len(items) == 0 {
		return nil, output.New("INVALID_REQUEST", "The batch has no requests.", `Write one request per line, such as {"method": "GET", "path": "/api/me"}.`, map[string]any{"batch": from})
	}
	return items, nil
}
