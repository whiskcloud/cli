package connect

import (
	"reflect"
	"testing"
)

func filled(t reflect.Type) reflect.Value {
	v := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.Pointer:
		v.Set(filled(t.Elem()).Addr())
	case reflect.Struct:
		for i := range t.NumField() {
			v.Field(i).Set(filled(t.Field(i).Type))
		}
	case reflect.Slice:
		v.Set(reflect.Append(v, filled(t.Elem())))
	case reflect.Map:
		v.Set(reflect.MakeMap(t))
		v.SetMapIndex(filled(t.Key()), filled(t.Elem()))
	case reflect.String:
		v.SetString("X")
	case reflect.Int:
		v.SetInt(1)
	case reflect.Float64:
		v.SetFloat(1)
	default:
	}
	return v
}

func TestDefaultsKeepEveryFilledField(t *testing.T) {
	c := filled(reflect.TypeFor[Connection]()).Interface().(Connection)
	want := filled(reflect.TypeFor[Connection]()).Interface().(Connection)
	want.Auth.SignIn.ClientAuth = "x"
	if got := c.WithDefaults(); !reflect.DeepEqual(got, want) {
		t.Fatalf("a field was lost: %#v", got)
	}
}
