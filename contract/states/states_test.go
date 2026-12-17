package states

import (
	"errors"
	"slices"
	"testing"
)

var jobs = Machine{
	Name: "jobs", Table: "jobs", Column: "status",
	Starts: []string{"queued"},
	Moves: map[string][]string{
		"queued":  {"running"},
		"running": {"done", "failed", "queued"},
		"done":    {"queued"},
		"failed":  {"queued"},
	},
}

var restores = Machine{
	Name: "restores", Table: "restores", Column: "status",
	Starts: []string{"queued"},
	Moves: map[string][]string{
		"queued":  {"running", "failed"},
		"running": {"done", "failed"},
	},
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		name string
		m    Machine
		ok   bool
	}{
		{"whole", Machine{Name: "m", Starts: []string{"a"}, Moves: map[string][]string{"a": {"b"}, "b": {"a"}}}, true},
		{"no start", Machine{Name: "m", Moves: map[string][]string{"a": {"b"}}}, false},
		{"no name", Machine{Starts: []string{"a"}}, false},
		{"unreached", Machine{Name: "m", Starts: []string{"a"}, Moves: map[string][]string{"b": {"a"}}}, false},
		{"to itself", Machine{Name: "m", Starts: []string{"a"}, Moves: map[string][]string{"a": {"a"}}}, false},
		{"table without column", Machine{Name: "m", Table: "t", Starts: []string{"a"}}, false},
	} {
		if err := Check(c.m); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestMove(t *testing.T) {
	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{"queued", "running", true},
		{"running", "running", true},
		{"running", "done", true},
		{"done", "queued", true},
		{"queued", "done", false},
		{"done", "failed", false},
		{"", "running", false},
	} {
		err := jobs.Move(c.from, c.to)
		if (err == nil) != c.ok {
			t.Errorf("%s -> %s: %v", c.from, c.to, err)
		}
		var r *Refused
		if err != nil && (!errors.As(err, &r) || r.Machine != "jobs" || r.From != c.from || r.To != c.to) {
			t.Errorf("%s -> %s: %#v", c.from, c.to, err)
		}
	}
	if jobs.Start("queued") != nil || jobs.Start("running") == nil {
		t.Error("jobs start queued alone")
	}
}

func TestPath(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     []string
	}{
		{"queued", "done", []string{"running", "done"}},
		{"queued", "queued", nil},
		{"failed", "done", []string{"queued", "running", "done"}},
	} {
		if got := jobs.Path(c.from, c.to); !slices.Equal(got, c.want) {
			t.Errorf("%s -> %s: %v, want %v", c.from, c.to, got, c.want)
		}
	}
	if got := restores.Path("done", "queued"); got != nil {
		t.Errorf("done reaches queued: %v", got)
	}
}
