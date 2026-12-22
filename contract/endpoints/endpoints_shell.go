//purity:shell

package endpoints

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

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
	query, body := carried(in)
	return out, do(ctx, r.Method, path+query, body, answerInto(&out))
}

func carried[In any](in In) (string, any) {
	none := isNone[In]()
	if none {
		return "", nil
	}
	queried := hasQuery(reflect.TypeFor[In]())
	if queried {
		return Query(in), nil
	}
	return "", in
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
	structured := isStruct(v)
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

func splitPattern(pattern string) (string, string) {
	method, path, ok := strings.Cut(pattern, " ")
	broken := malformed(method, path, ok)
	if broken {
		panic("endpoints: a route's pattern is \"METHOD /v1/path\", got " + strconv.Quote(pattern))
	}
	return method, path
}

func isNone[T any]() bool { return reflect.TypeFor[T]() == reflect.TypeFor[None]() }

func isStruct(v reflect.Value) bool { return v.Kind() == reflect.Struct }
