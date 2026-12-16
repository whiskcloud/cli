package whisk

import (
	"errors"
	"testing"
)

func TestAnUnknownCommandNamesWhereThatWordIs(t *testing.T) {
	paths := []string{"whisk", "whisk access", "whisk access show", "whisk apps", "whisk apps list", "whisk restore", "whisk restore files", "whisk uploads"}
	cases := []struct {
		name, word, here, want string
	}{
		{"a group's word that lives at the top", "access", "whisk apps", "There is no whisk apps access. Run whisk access; add --help to see what it takes."},
		{"a top word that lives in a group", "files", "whisk", "There is no whisk files. Run whisk restore files; add --help to see what it takes."},
		{"a word nowhere", "teleport", "whisk", ""},
	}
	for _, tc := range cases {
		if got := elsewhereHint(tc.word, tc.here, paths); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if unknownWord("whisk apps", nil, paths) != nil {
		t.Fatal("a group run alone shows its help")
	}
	err := unknownWord("whisk apps", []string{"access"}, paths)
	if err == nil || err.Error() != `unknown command "access" for "whisk apps"` || elsewhereOf(err) == "" || elsewhereOf(errors.New("x")) != "" {
		t.Fatalf("got %v, hint %q", err, elsewhereOf(err))
	}
}
