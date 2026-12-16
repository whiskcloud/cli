package whisk

import "testing"

func TestPatchUploadRequest(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, c := range []struct {
		name            string
		public, private bool
		canonical, path *string
		visibility      string
		refused         bool
	}{
		{"a canonical address", false, false, str("https://example.com/spec.pdf"), nil, "", false},
		{"public and an empty canonical", true, false, str(""), nil, "public", false},
		{"a path", false, false, nil, str("/specs/spec.pdf"), "", false},
		{"an empty path names none", false, false, nil, str(""), "", false},
		{"private", false, true, nil, nil, "private", false},
		{"public wins when both are given", true, true, nil, nil, "public", false},
		{"nothing to change", false, false, nil, nil, "", true},
	} {
		req, refusal := patchUploadRequest(c.public, c.private, c.canonical, c.path, "01PDF")
		if c.refused {
			if refusal == nil || refusal.Code != "INVALID_REQUEST" || refusal.Message != "Nothing to change." ||
				refusal.Fix != "Pass --public, --private, --path <path> or --canonical <url>, such as: whisk uploads set 01PDF --canonical https://example.com/spec-sheet.pdf" {
				t.Errorf("%s: %+v", c.name, refusal)
			}
			continue
		}
		if refusal != nil || req.Visibility != c.visibility || req.Canonical != c.canonical || req.Path != c.path {
			t.Errorf("%s: %+v %+v", c.name, req, refusal)
		}
	}
	if changedString(false, "x") != nil || *changedString(true, "") != "" || *changedString(true, "x") != "x" {
		t.Error("changedString")
	}
}
