package whisk

import (
	"strings"
	"testing"
)

func TestDisplayNameProblem(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"fine", "Lakeside Supply", ""},
		{"empty", "", "The display name cannot be empty."},
		{"61 runes", strings.Repeat("a", MaxDisplayName+1), "The display name is over 60 characters."},
		{"60 runes", strings.Repeat("a", MaxDisplayName), ""},
		{"60 multibyte runes", strings.Repeat("é", MaxDisplayName), ""},
		{"61 multibyte runes", strings.Repeat("é", MaxDisplayName+1), "The display name is over 60 characters."},
		{"newline", "Two\nlines", "The display name holds a control character."},
		{"tab", "Two\tcolumns", "The display name holds a control character."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := displayNameProblem(c.in); got != c.want {
				t.Errorf("displayNameProblem(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
	if got := displayNameProblem(strings.TrimSpace("  ")); got == "" {
		t.Errorf("a name of only spaces is trimmed to nothing and refused")
	}
}
