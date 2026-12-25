//purity:shell

package endpoints

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/over"
)

func New[In, Out any](pattern string) Route[In, Out] {
	method, path := splitPattern(pattern)
	q := reflect.TypeFor[In]()
	stuck := cannotCarry(method, hasQuery(q), isNone[In]())
	if stuck {
		panic("endpoints: " + pattern + " takes " + q.String() + ", and a GET or HEAD sends no body: tag its fields query")
	}
	return Route[In, Out]{Method: method, Path: path}
}

func (r Route[In, Out]) Wire() (in, out reflect.Type) {
	return reflect.TypeFor[In](), reflect.TypeFor[Out]()
}

func Call[Out any](ctx context.Context, do Doer, r Route[None, Out], values ...string) (Out, error) {
	return Send(ctx, do, r, None{}, values...)
}

func Send[In, Out any](ctx context.Context, do Doer, r Route[In, Out], in In, values ...string) (Out, error) {
	var out Out
	path, err := r.URL(values...)
	if err != nil {
		return out, err
	}
	body := sentBody(isNone[In](), hasQuery(reflect.TypeFor[In]()), in)
	return out, do(ctx, r.Method, path+Query(in), body, answerInto(&out))
}

func answerInto[Out any](out *Out) any {
	none := isNone[Out]()
	if none {
		return nil
	}
	return out
}

func Query(in any) string {
	v := reflect.Indirect(reflect.ValueOf(in))
	structured := v.Kind() == reflect.Struct
	if !structured {
		return ""
	}
	params := over.MapAt(make([]queryParam, v.NumField()), func(i int, _ queryParam) queryParam { return paramAt(v, i) })
	return queryString(params)
}

func paramAt(v reflect.Value, i int) queryParam {
	field := v.Field(i)
	name, tagged := v.Type().Field(i).Tag.Lookup("query")
	sent := sends(name, tagged, field.IsZero())
	if sent {
		return queryParam{name: name, sent: true, values: queryValues(field)}
	}
	return queryParam{}
}

func queryValues(f reflect.Value) []string {
	kind := f.Kind()
	switch kind {
	case reflect.Slice:
		return over.MapAt(make([]string, f.Len()), func(i int, _ string) string { return fmt.Sprint(f.Index(i).Interface()) })
	default:
		return []string{fmt.Sprint(f.Interface())}
	}
}

func QueryNames(t reflect.Type) []string {
	d := newDescriber()
	at := d.describe(t)
	return queryNames(d.shapes, at)
}

func hasQuery(t reflect.Type) bool { return len(QueryNames(t)) > 0 }

func Exec(ctx context.Context, do Doer, r Route[None, None], values ...string) error {
	_, err := Send(ctx, do, r, None{}, values...)
	return err
}

func isNone[T any]() bool { return reflect.TypeFor[T]() == reflect.TypeFor[None]() }

func (t *Table) Add(specs ...Spec) struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.specs = slices.Concat(t.specs, specs)
	return struct{}{}
}

func (t *Table) Sorted() []Spec {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.SortedFunc(slices.Values(t.specs), func(a, b Spec) int { return strings.Compare(a.Pattern(), b.Pattern()) })
}

func Public() []Spec {
	table := public
	return table.Sorted()
}

func All[In, T any](ctx context.Context, do Doer, r Route[In, apitypes.Page[T]], in In, values ...string) ([]T, error) {
	fields := queryFields(reflect.ValueOf(&in).Elem())
	cursor, ok := fields["cursor"]
	if !ok {
		page, err := Send(ctx, do, r, in, values...)
		return onlyPage(r.Pattern(), page, err)
	}
	fillLimit(fields)
	all := []T{}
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

func fillLimit(fields map[string]reflect.Value) {
	limit, ok := fields["limit"]
	if !ok {
		return
	}
	if limit.Interface() == any(0) {
		limit.SetInt(100)
	}
}

func queryFields(v reflect.Value) map[string]reflect.Value {
	if v.Kind() != reflect.Struct {
		return nil
	}
	named := map[string]reflect.Value{}
	for i := range v.NumField() {
		named[v.Type().Field(i).Tag.Get("query")] = v.Field(i)
	}
	return named
}
