//purity:shell

package endpoints

import (
	"encoding"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/whisk-run/contract/over"
)

type describer struct {
	shapes []shape
	seen   map[reflect.Type]int
}

func newDescriber() *describer { return &describer{seen: map[reflect.Type]int{}} }

func (d *describer) describe(t reflect.Type) int {
	known, found := d.seen[t]
	if found {
		return known
	}
	at := len(d.shapes)
	d.seen[t] = at
	d.shapes = slices.Concat(d.shapes, []shape{{}})
	d.shapes[at] = d.facts(t)
	return at
}

var spelledTypes = map[reflect.Type]shape{
	reflect.TypeFor[None]():            {none: true},
	reflect.TypeFor[time.Time]():       {instant: true},
	reflect.TypeFor[json.RawMessage](): {raw: true},
}

func (d *describer) facts(t reflect.Type) shape {
	known := spelledTypes[t]
	return shape{
		kind:     t.Kind(),
		name:     t.Name(),
		pkg:      t.PkgPath(),
		text:     t.String(),
		none:     known.none,
		instant:  known.instant,
		raw:      known.raw,
		marshals: marshalsItself(t),
		elem:     d.element(t),
		members:  d.members(t),
	}
}

func (d *describer) element(t reflect.Type) int {
	kind := t.Kind()
	switch kind {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return d.describe(t.Elem())
	default:
		return 0
	}
}

func (d *describer) members(t reflect.Type) []member {
	kind := t.Kind()
	switch kind {
	case reflect.Struct:
		return over.MapAt(make([]reflect.StructField, t.NumField()), func(i int, _ reflect.StructField) member { return d.member(t.Field(i)) })
	default:
		return nil
	}
}

func (d *describer) member(f reflect.StructField) member {
	tag, tagged := f.Tag.Lookup("json")
	query, queried := f.Tag.Lookup("query")
	return member{name: f.Name, exported: f.IsExported(), anonymous: f.Anonymous, json: tag, tagged: tagged, query: query, queried: queried, of: d.describe(f.Type)}
}

func marshalsItself(t reflect.Type) bool {
	kind := t.Kind()
	switch kind {
	case reflect.Pointer, reflect.Interface:
		return false
	default:
	}
	pointer := reflect.PointerTo(t)
	marshalers := []reflect.Type{reflect.TypeFor[json.Marshaler](), reflect.TypeFor[encoding.TextMarshaler]()}
	return slices.ContainsFunc(marshalers, func(m reflect.Type) bool { return implements(t, pointer, m) })
}

func implements(t, pointer, m reflect.Type) bool {
	return t.Implements(m) || pointer.Implements(m)
}

func Wire(specs []Spec) map[string]any {
	d := newDescriber()
	routes := over.Map(specs, d.route)
	return wireDocument(d.shapes, routes)
}

func (d *describer) route(s Spec) routeShape {
	in, out := s.Wire()
	return routeShape{pattern: s.Pattern(), in: d.describe(in), out: d.describe(out)}
}

func Body(s Spec, components map[string]any) map[string]any {
	in, _ := s.Wire()
	d := newDescriber()
	at := d.describe(in)
	w := writer{shapes: d.shapes}
	sent := w.sendsBody(at)
	if !sent {
		return nil
	}
	g := &schemas{defs: components, ref: "#/components/schemas/", closed: true}
	return g.of(in)
}

func QueryTypes(s Spec) map[string]string {
	in, _ := s.Wire()
	d := newDescriber()
	at := d.describe(in)
	return queryTypes(querySchema(d.shapes, at))
}

func (g *schemas) of(t reflect.Type) map[string]any {
	d := newDescriber()
	at := d.describe(t)
	w := writer{shapes: d.shapes, ref: g.ref, closed: g.closed}
	maps.Copy(g.defs, w.definitions([]int{at}, slices.Collect(maps.Keys(g.defs))))
	return w.of(at)
}
