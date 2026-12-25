//purity:shell

package apitypes

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/whisk-run/contract/over"
)

func TypeScript() (string, error) { return render(wireTypes(), enumSets(), "") }

func EnumOf[T ~string](name, list string, values ...T) Enum {
	t, e := enumOf(name, list, values...)
	return Enum{typ: t, set: e}
}

func TypeScriptWith(regen string, types []any, extra []Enum) (string, error) {
	all := enumSets()
	for _, e := range extra {
		_, dup := all[e.typ]
		if dup {
			return "", fmt.Errorf("%s is listed twice", e.typ)
		}
		all[e.typ] = e.set
	}
	return render(slices.Concat(wireTypes(), types), all, regen)
}

func enumOf[T ~string](name, list string, values ...T) (reflect.Type, enumSet) {
	out := over.Map(values, func(v T) string { return string(v) })
	return reflect.TypeFor[T](), enumSet{name: name, list: list, values: out}
}

func render(types []any, enums map[reflect.Type]enumSet, regen string) (string, error) {
	decls := over.Map(types, declared)
	names := over.Table(decls, func(d declaration) (reflect.Type, string) {
		t := reflect.TypeOf(d.sample)
		return t, cmp.Or(d.name, t.Name())
	})
	d := &describer{names: names, enums: enums, seen: map[reflect.Type]int{}}
	out := over.Map(decls, d.written)
	return typescript(d.shapes, out, regen)
}

func (d *describer) written(decl declaration) written {
	t := reflect.TypeOf(decl.sample)
	label := labelled(cmp.Or(decl.name, t.Name()), decl.param)
	return written{label: label, param: decl.param, at: d.describe(t)}
}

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
	reflect.TypeFor[time.Time]():       {instant: true},
	reflect.TypeFor[json.RawMessage](): {raw: true},
	reflect.TypeFor[typeParam]():       {param: true},
}

func (d *describer) facts(t reflect.Type) shape {
	known := spelledTypes[t]
	alias, aliased := d.names[t]
	enum, isEnum := d.enums[t]
	kind := t.Kind()
	return shape{
		kind:    kind,
		name:    t.Name(),
		pkg:     t.PkgPath(),
		text:    t.String(),
		instant: known.instant,
		raw:     known.raw,
		param:   known.param,
		isEnum:  isEnum,
		enum:    enum,
		aliased: aliased,
		alias:   alias,
		elem:    d.element(t),
		length:  length(t),
		keyKind: keyKind(t),
		members: d.members(t),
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

func length(t reflect.Type) int {
	kind := t.Kind()
	switch kind {
	case reflect.Array:
		return t.Len()
	default:
		return 0
	}
}

func keyKind(t reflect.Type) reflect.Kind {
	kind := t.Kind()
	switch kind {
	case reflect.Map:
		return t.Key().Kind()
	default:
		return reflect.Invalid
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
	return member{name: f.Name, exported: f.IsExported(), anonymous: f.Anonymous, json: f.Tag.Get("json"), of: d.describe(f.Type)}
}

func (a *additions) addWire(types ...any) struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wire = slices.Concat(a.wire, types)
	return struct{}{}
}

func (a *additions) addEnum(t reflect.Type, e enumSet) struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.enums[t] = e
	return struct{}{}
}

func wireTypes() []any {
	more.mu.Lock()
	defer more.mu.Unlock()
	return slices.Concat(baseWire, more.wire)
}

func enumSets() map[reflect.Type]enumSet {
	more.mu.Lock()
	defer more.mu.Unlock()
	all := maps.Clone(baseEnums)
	maps.Copy(all, more.enums)
	return all
}
