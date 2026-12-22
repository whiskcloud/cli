package endpoints

import (
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type shape struct {
	kind     reflect.Kind
	name     string
	pkg      string
	text     string
	none     bool
	instant  bool
	raw      bool
	marshals bool
	elem     int
	members  []member
}

type member struct {
	name      string
	exported  bool
	anonymous bool
	json      string
	tagged    bool
	query     string
	queried   bool
	of        int
}

type routeShape struct {
	pattern string
	in      int
	out     int
}

type schemas struct {
	defs   map[string]any
	ref    string
	closed bool
}

type definition struct {
	name string
	at   int
}

type writer struct {
	shapes []shape
	ref    string
	closed bool
}

var pkgPath = regexp.MustCompile(`[\w.-]+(/[\w.-]+)+\.`)

func typeName(s shape) string {
	return pkgPath.ReplaceAllStringFunc(s.pkg+"."+s.name, func(s string) string {
		return s[strings.LastIndex(s[:len(s)-1], "/")+1:]
	})
}

func wireDocument(shapes []shape, routes []routeShape) map[string]any {
	w := writer{shapes: shapes, ref: "#/$defs/"}
	roots := over.Flat(routes, func(r routeShape) []int {
		if w.sendsBody(r.in) {
			return []int{r.out, r.in}
		}
		return []int{r.out}
	})
	return map[string]any{
		"routes": maps.Collect(func(yield func(string, any) bool) {
			for _, r := range routes {
				if !yield(r.pattern, w.route(r)) {
					return
				}
			}
		}),
		"$defs": w.definitions(roots, nil),
	}
}

func (w writer) route(r routeShape) map[string]any {
	answer := w.of(r.out)
	switch {
	case w.shapes[r.in].none:
		return map[string]any{"answer": answer}
	case len(queryNames(w.shapes, r.in)) > 0:
		return map[string]any{"answer": answer, "query": querySchema(w.shapes, r.in)}
	}
	return map[string]any{"answer": answer, "body": w.of(r.in)}
}

func (w writer) sendsBody(at int) bool {
	return !w.shapes[at].none && len(queryNames(w.shapes, at)) == 0
}

func (w writer) definitions(roots []int, known []string) map[string]any {
	found := over.Fold(roots, make([]definition, 0), func(found []definition, at int) []definition {
		return w.reach(at, known, found)
	})
	return maps.Collect(func(yield func(string, any) bool) {
		for _, d := range found {
			if !yield(d.name, w.structSchema(d.at)) {
				return
			}
		}
	})
}

func (w writer) reach(at int, known []string, found []definition) []definition {
	s := w.shapes[at]
	if s.none || s.instant || s.raw || s.marshals {
		return found
	}
	switch s.kind {
	case reflect.Pointer, reflect.Map:
		return w.reach(s.elem, known, found)
	case reflect.Slice, reflect.Array:
		if w.shapes[s.elem].kind == reflect.Uint8 {
			return found
		}
		return w.reach(s.elem, known, found)
	case reflect.Struct:
		return w.reachStruct(at, known, found)
	default:
		return found
	}
}

func (w writer) reachStruct(at int, known []string, found []definition) []definition {
	s := w.shapes[at]
	if s.name == "" {
		return w.reachMembers(at, known, found)
	}
	name := typeName(s)
	if slices.Contains(known, name) || slices.ContainsFunc(found, func(d definition) bool { return d.name == name }) {
		return found
	}
	return w.reachMembers(at, known, slices.Concat(found, []definition{{name: name, at: at}}))
}

func (w writer) reachMembers(at int, known []string, found []definition) []definition {
	return over.Fold(w.inOrder(at), found, func(found []definition, m member) []definition {
		switch {
		case m.skipped():
			return found
		case w.embeds(m):
			return w.reachMembers(w.deref(m.of), known, found)
		case !m.exported:
			return found
		}
		return w.reach(m.of, known, found)
	})
}

func (w writer) inOrder(at int) []member {
	members := w.shapes[at].members
	return slices.Concat(over.Keep(members, w.embeds), over.Keep(members, func(m member) bool { return !w.embeds(m) }))
}

func (m member) skipped() bool {
	name, opts, _ := strings.Cut(m.json, ",")
	return name == "-" && opts == ""
}

func (w writer) deref(at int) int {
	if w.shapes[at].kind == reflect.Pointer {
		return w.shapes[at].elem
	}
	return at
}

func (w writer) embeds(m member) bool {
	return m.anonymous && !m.tagged && w.shapes[w.deref(m.of)].kind == reflect.Struct
}

func (w writer) of(at int) map[string]any {
	s := w.shapes[at]
	switch {
	case s.none:
		return map[string]any{"type": "null"}
	case s.instant:
		return map[string]any{"type": "string", "format": "date-time"}
	case s.raw:
		return map[string]any{}
	case s.marshals:
		return map[string]any{"x-marshals": typeName(s)}
	}
	switch s.kind {
	case reflect.Pointer:
		return w.of(s.elem)
	case reflect.Bool:
		return named(s, "boolean")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return named(s, "integer")
	case reflect.Float32, reflect.Float64:
		return named(s, "number")
	case reflect.String:
		return named(s, "string")
	case reflect.Slice, reflect.Array:
		if w.shapes[s.elem].kind == reflect.Uint8 {
			return map[string]any{"type": "string", "format": "byte"}
		}
		return map[string]any{"type": "array", "items": w.of(s.elem)}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": w.of(s.elem)}
	case reflect.Interface:
		return map[string]any{}
	case reflect.Struct:
		if s.name == "" {
			return w.structSchema(at)
		}
		return map[string]any{"$ref": w.ref + typeName(s)}
	default:
		return map[string]any{"x-unsupported": s.text}
	}
}

func named(s shape, kind string) map[string]any {
	if s.name != "" && s.pkg != "" {
		return map[string]any{"type": kind, "x-type": typeName(s)}
	}
	return map[string]any{"type": kind}
}

type property struct {
	name     string
	schema   any
	own      bool
	required bool
}

func (w writer) properties(at int) []property {
	return over.Flat(w.inOrder(at), w.property)
}

func (w writer) structSchema(at int) map[string]any {
	found := w.properties(at)
	props := maps.Collect(func(yield func(string, any) bool) {
		for _, p := range found {
			if !yield(p.name, p.schema) {
				return
			}
		}
	})
	if w.closed {
		return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	}
	required := requiredNames(found)
	if len(required) == 0 {
		return map[string]any{"type": "object", "properties": props}
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

func requiredNames(found []property) []string {
	own := over.Set(over.Map(over.Keep(found, func(p property) bool { return p.own }), func(p property) string { return p.name }))
	asked := over.Keep(found, func(p property) bool { return p.required && (p.own || !own[p.name]) })
	return over.Unique(slices.Sorted(slices.Values(over.Map(asked, func(p property) string { return p.name }))))
}

func (w writer) property(m member) []property {
	name, opts, _ := strings.Cut(m.json, ",")
	switch {
	case m.skipped():
		return nil
	case w.embeds(m):
		return w.promoted(w.deref(m.of))
	case !m.exported:
		return nil
	}
	if name == "" {
		return []property{w.field(m.name, opts, m.of)}
	}
	return []property{w.field(name, opts, m.of)}
}

func (w writer) promoted(at int) []property {
	found := w.properties(at)
	required := w.requiredOf(found)
	last := maps.Collect(func(yield func(string, any) bool) {
		for _, p := range found {
			if !yield(p.name, p.schema) {
				return
			}
		}
	})
	return over.Map(slices.Sorted(maps.Keys(last)), func(name string) property {
		return property{name: name, schema: last[name], required: slices.Contains(required, name)}
	})
}

func (w writer) requiredOf(found []property) []string {
	if w.closed {
		return nil
	}
	return requiredNames(found)
}

func (w writer) field(name, opts string, at int) property {
	required := !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero")
	if strings.Contains(opts, "string") {
		return property{name: name, schema: map[string]any{"type": "string", "x-encodes": w.of(at)}, own: true, required: required}
	}
	return property{name: name, schema: w.of(at), own: true, required: required}
}

func queryNames(shapes []shape, at int) []string {
	s := shapes[pointee(shapes, at)]
	tagged := over.Keep(s.members, func(m member) bool { return m.queried && m.query != "-" })
	return over.Unique(slices.Sorted(slices.Values(over.Map(tagged, func(m member) string { return m.query }))))
}

func pointee(shapes []shape, at int) int {
	return over.While(at, func(at int) bool { return shapes[at].kind == reflect.Pointer }, func(at int) int { return shapes[at].elem })
}

func querySchema(shapes []shape, at int) map[string]any {
	w := writer{shapes: shapes}
	return maps.Collect(func(yield func(string, any) bool) {
		for _, m := range shapes[at].members {
			if m.queried && m.query != "-" && !yield(m.query, w.of(m.of)) {
				return
			}
		}
	})
}

func queryTypes(schema map[string]any) map[string]string {
	return maps.Collect(func(yield func(string, string) bool) {
		for _, name := range slices.Sorted(maps.Keys(schema)) {
			field, _ := schema[name].(map[string]any)
			t, _ := field["type"].(string)
			if !yield(name, t) {
				return
			}
		}
	})
}
