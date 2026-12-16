package routes

import "testing"

func TestAmbiguous(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/", false},
		{"?/../x", false},
		{"#/./x", false},
		{"/a?/../x", false},
		{"/private", false},
		{"/public/a/b", false},
		{"/public/a.b/c..d/...", false},
		{"/.well-known/x", false},
		{"/.whisk/login", false},
		{"/files/report%20q3.pdf", false},
		{"/public/..", true},
		{"/public/../private", true},
		{"/public/x/../../admin", true},
		{"/public/./x", true},
		{"/public/%2e%2e/private", true},
		{"/public/%2E%2E/private", true},
		{"/public/.%2e/private", true},
		{"/public/%2e/x", true},
		{"/public/..%2fprivate", true},
		{"/public%2F..%2Fprivate", true},
		{"/public/..\\private", true},
		{"/public/%5c../private", true},
		{"/public/%zz", true},
		{"/files/a%2Fb", false},
		{"/files/a%5Cb", false},
		{"/files/a\\b", false},
		{"/public/../private?x=1", true},
		{"/ok?next=/a/../b", false},
		{"/public/%252e%252e/private", false},
	}
	for _, c := range cases {
		if got := Ambiguous(c.path); got != c.want {
			t.Errorf("Ambiguous(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestBeforeQuery(t *testing.T) {
	for path, want := range map[string]string{
		"":         "",
		"/a":       "/a",
		"/a?b":     "/a",
		"/a#b":     "/a",
		"?b":       "",
		"/a?b#c?d": "/a",
	} {
		if got := beforeQuery(path); got != want {
			t.Errorf("beforeQuery(%q) = %q, want %q", path, got, want)
		}
	}
}
