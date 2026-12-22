package endpoints

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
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

func (t *Table) Add(specs ...Spec) struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.specs = append(t.specs, specs...)
	return struct{}{}
}

func (t *Table) Sorted() []Spec {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := slices.Clone(t.specs)
	slices.SortFunc(out, func(a, b Spec) int { return strings.Compare(a.Pattern(), b.Pattern()) })
	return out
}

var public = &Table{}

func Public() []Spec { return public.Sorted() }

func All[In, T any](ctx context.Context, do Doer, r Route[In, apitypes.Page[T]], in In, values ...string) ([]T, error) {
	all := []T{}
	q := reflect.ValueOf(&in).Elem()
	cursor, limit := queryField(q, "cursor"), queryField(q, "limit")
	if !cursor.IsValid() {
		page, err := Send(ctx, do, r, in, values...)
		switch {
		case err != nil:
			return nil, err
		case page.NextCursor != "":
			return nil, fmt.Errorf("endpoints: %s answered a next page and takes no cursor to ask for it", r.Pattern())
		}
		return append(all, page.Items...), nil
	}
	if limit.IsValid() && limit.CanInt() && limit.Int() == 0 {
		limit.SetInt(100)
	}
	for {
		page, err := Send(ctx, do, r, in, values...)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.NextCursor == "" {
			return all, nil
		}
		cursor.SetString(page.NextCursor)
	}
}

func queryField(v reflect.Value, name string) reflect.Value {
	if v.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	for i := range v.NumField() {
		if v.Type().Field(i).Tag.Get("query") == name {
			return v.Field(i)
		}
	}
	return reflect.Value{}
}
