package endpoints

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/over"
)

type None struct{}

type Route[In, Out any] struct {
	Method string
	Path   string
}

func (r Route[In, Out]) Pattern() string { return r.Method + " " + r.Path }

func (r Route[In, Out]) URL(values ...string) (string, error) {
	return fill(r.Path, values)
}

type Spec interface {
	Pattern() string
	Wire() (in, out reflect.Type)
}

type Doer func(ctx context.Context, method, path string, in, out any) error

func hasBody(method string) bool {
	return method != http.MethodGet && method != http.MethodHead
}

func fill(path string, values []string) (string, error) {
	segs := strings.Split(path, "/")
	holes := over.Keep(segs, isHole)
	switch {
	case len(values) < len(holes):
		return "", fmt.Errorf("endpoints: %s needs a value for %s, and only %d were given", path, holes[len(values)], len(values))
	case len(values) > len(holes):
		return "", fmt.Errorf("endpoints: %s takes %d values, and %d were given", path, len(holes), len(values))
	}
	before := over.Scan(segs, 0, func(_, n int, s string) int {
		if isHole(s) {
			return n + 1
		}
		return n
	})
	return strings.Join(over.MapAt(segs, func(i int, s string) string {
		if isHole(s) {
			return Segment(values[before[i]])
		}
		return s
	}), "/"), nil
}

func isHole(segment string) bool {
	return strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")
}

func malformed(method, path string, cut bool) bool {
	return !cut || method == "" || !strings.HasPrefix(path, "/v1/")
}

func cannotCarry(method string, queried, nothing bool) bool {
	return !hasBody(method) && !queried && !nothing
}

type queryParam struct {
	name   string
	sent   bool
	values []string
}

func sends(name string, tagged, zero bool) bool { return tagged && name != "-" && !zero }

func queryString(params []queryParam) string {
	q := url.Values(maps.Collect(func(yield func(string, []string) bool) {
		for _, p := range params {
			if p.sent && !yield(p.name, p.values) {
				return
			}
		}
	}))
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

func Segment(s string) string {
	switch s {
	case ".":
		return "%2E"
	case "..":
		return "%2E%2E"
	}
	return url.PathEscape(s)
}

type Table struct {
	mu    sync.Mutex
	specs []Spec
}

var public = &Table{}

func sentBody(nothing, queried bool, in any) any {
	if nothing || queried {
		return nil
	}
	return in
}

func onlyPage[T any](pattern string, page apitypes.Page[T], err error) ([]T, error) {
	switch {
	case err != nil:
		return nil, err
	case page.NextCursor != "":
		return nil, fmt.Errorf("endpoints: %s answered a next page and takes no cursor to ask for it", pattern)
	}
	return append([]T{}, page.Items...), nil
}

func splitPattern(pattern string) (string, string) {
	method, path, ok := strings.Cut(pattern, " ")
	broken := malformed(method, path, ok)
	if broken {
		panic("endpoints: a route's pattern is \"METHOD /v1/path\", got " + strconv.Quote(pattern))
	}
	return method, path
}
