package manifest

import (
	"encoding/json"
	"testing"
)

func TestSameContainer(t *testing.T) {
	fields := func(m Manifest) map[string]json.RawMessage {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]json.RawMessage{}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	base := Manifest{Name: "orders", Routes: Routes{Public: []string{"/health"}}, Secrets: []string{"STRIPE_API_KEY"}, Health: Health{Path: "/health"}}
	with := func(f func(*Manifest)) Manifest {
		m := base
		f(&m)
		return m
	}
	cases := []struct {
		name  string
		after Manifest
		want  bool
	}{
		{"nothing changed", base, true},
		{"a public route", with(func(m *Manifest) { m.Routes = Routes{Public: []string{"/health", "/menu"}} }), true},
		{"a call", with(func(m *Manifest) { m.Calls = []string{"stock"} }), true},
		{"the listing", with(func(m *Manifest) { m.Title, m.Description, m.Category = "Orders", "Takes orders", "sales" }), true},
		{"accepted callers", with(func(m *Manifest) { m.AcceptedCallers = &[]string{"website"} }), true},
		{"a secret the process reads", with(func(m *Manifest) { m.Secrets = []string{"STRIPE_API_KEY", "RESEND_API_KEY"} }), false},
		{"always on", with(func(m *Manifest) { m.AlwaysOn = true }), false},
		{"egress", with(func(m *Manifest) { m.Egress = EgressClosed }), false},
		{"the health path", with(func(m *Manifest) { m.Health = Health{Path: "/up"} }), false},
		{"the build", with(func(m *Manifest) { m.Env = map[string]string{"MODE": "fast"} }), false},
	}
	for _, c := range cases {
		if got := SameContainer(fields(base), fields(c.after)); got != c.want {
			t.Errorf("%s: SameContainer = %v, want %v", c.name, got, c.want)
		}
	}
	if SameContainer(map[string]json.RawMessage{"name": json.RawMessage(`"a"`)}, map[string]json.RawMessage{"name": json.RawMessage(`"a"`), "storage": json.RawMessage(`true`)}) {
		t.Error("a setting only one side has counts as a change")
	}
}
