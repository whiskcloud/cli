package manifest

import (
	"reflect"
	"testing"
)

func filled(t reflect.Type, depth int) reflect.Value {
	v := reflect.New(t).Elem()
	if depth > 6 {
		return v
	}
	switch t.Kind() {
	case reflect.Struct:
		for i := range t.NumField() {
			v.Field(i).Set(filled(t.Field(i).Type, depth+1))
		}
	case reflect.Pointer:
		p := reflect.New(t.Elem())
		p.Elem().Set(filled(t.Elem(), depth+1))
		v.Set(p)
	case reflect.Slice:
		v.Set(reflect.Append(v, filled(t.Elem(), depth+1)))
	case reflect.Map:
		m := reflect.MakeMap(t)
		m.SetMapIndex(filled(t.Key(), depth+1), filled(t.Elem(), depth+1))
		v.Set(m)
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int:
		v.SetInt(7)
	default:
		panic("no value for " + t.String())
	}
	return v
}

func TestDefaultsKeepEveryField(t *testing.T) {
	m := filled(reflect.TypeFor[Manifest](), 0).Interface().(Manifest)
	got := withDefaults(m)
	mv, gv := reflect.ValueOf(m), reflect.ValueOf(got)
	for i := range mv.NumField() {
		name := mv.Type().Field(i).Name
		if name == "Connections" {
			continue
		}
		if !reflect.DeepEqual(mv.Field(i).Interface(), gv.Field(i).Interface()) {
			t.Errorf("%s: withDefaults turned %+v into %+v", name, mv.Field(i).Interface(), gv.Field(i).Interface())
		}
	}
}
