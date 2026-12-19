package manifest

import (
	"strings"
	"testing"
)

func TestApplyChange(t *testing.T) {
	const base = "whisk: 1\nname: crm\n"
	for _, tc := range []struct {
		name, src string
		change    Change
		want      string
		keys      int
	}{
		{"adds a caller to a missing list", base, Change{Add: map[string][]string{"accepted_callers": {"data-hub"}}}, base + "accepted_callers: [data-hub]\n", 1},
		{"adds to a list in place and keeps what follows", "whisk: 1\nname: crm\naccepted_callers: [website] # who calls\nalways_on: true\n",
			Change{Add: map[string][]string{"accepted_callers": {"data-hub", "website"}}}, "whisk: 1\nname: crm\naccepted_callers: [website, data-hub] # who calls\nalways_on: true\n", 1},
		{"replaces a block list and keeps the next key's comment", "whisk: 1\nname: crm\ncalls:\n  - orders\n  - stock\n\n# stays awake\nalways_on: true\n",
			Change{Remove: map[string][]string{"calls": {"stock"}}}, "whisk: 1\nname: crm\ncalls: [orders]\n\n# stays awake\nalways_on: true\n", 1},
		{"sets a nested value", base + "routes:\n  public: [/health]\n", Change{Set: map[string]any{"routes": map[string]any{"public": []any{"/health", "/"}}}},
			base + "routes:\n  public: [/health, /]\n", 1},
		{"removes a key set to nothing", base + "always_on: true\ncalls: [orders]\n", Change{Set: map[string]any{"always_on": nil}}, base + "calls: [orders]\n", 1},
		{"leaves the file when nothing changes", base + "calls: [orders]\n", Change{Add: map[string][]string{"calls": {"orders"}}}, base + "calls: [orders]\n", 0},
		{"keeps a word that reads as another type a word", base, Change{Set: map[string]any{"title": "true"}}, base + "title: \"true\"\n", 1},
		{"keeps CRLF endings", "whisk: 1\r\nname: crm\r\n", Change{Set: map[string]any{"always_on": true}}, "whisk: 1\r\nname: crm\r\nalways_on: true\r\n", 1},
		{"adds a newline before appending", "whisk: 1\nname: crm", Change{Set: map[string]any{"always_on": true}}, "whisk: 1\nname: crm\nalways_on: true\n", 1},
	} {
		got, err := Apply([]byte(tc.src), tc.change)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if string(got.YAML) != tc.want || len(got.Changed) != tc.keys || len(got.After) != tc.keys {
			t.Errorf("%s:\ngot  %q %v\nwant %q", tc.name, got.YAML, got.Changed, tc.want)
		}
	}
}

func TestApplyRefuses(t *testing.T) {
	const base = "whisk: 1\nname: crm\n"
	for _, tc := range []struct {
		name, src string
		change    Change
		says      string
	}{
		{"nothing named", base, Change{}, "at least one"},
		{"a build setting", base, Change{Set: map[string]any{"env": map[string]any{"MODE": "b"}}}, "deploy"},
		{"the name", base, Change{Set: map[string]any{"name": "other"}}, "rename"},
		{"set and added", base, Change{Set: map[string]any{"calls": []any{}}, Add: map[string][]string{"calls": {"x"}}}, "do one"},
		{"adding to a value that is no list", base + "always_on: true\n", Change{Add: map[string][]string{"always_on": {"x"}}}, "not a list"},
		{"an invalid result", base, Change{Add: map[string][]string{"accepted_callers": {"Not A Slug"}}}, "accepted_callers"},
		{"a flow mapping", "{whisk: 1, name: crm}\n", Change{Set: map[string]any{"always_on": true}}, "block mapping"},
	} {
		_, err := Apply([]byte(tc.src), tc.change)
		if err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v, want it to say %q", tc.name, err, tc.says)
		}
	}
}
