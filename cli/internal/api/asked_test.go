package api

import (
	"errors"
	"testing"

	"github.com/whisk-run/contract/endpoints"
)

func TestSent(t *testing.T) {
	for _, c := range []struct {
		name          string
		in            any
		none, queried bool
		query, path   string
		body          bool
	}{
		{"none", endpoints.None{}, true, false, "", "/x", false},
		{"query", endpoints.DeleteSecretQuery{App: "crm"}, false, true, "?app=crm", "/x?app=crm", false},
		{"empty query", endpoints.DeleteSecretQuery{}, false, true, "", "/x", false},
		{"body", Invite{Email: "a@b.example"}, false, false, "", "/x", true},
	} {
		p, b := sent("/x", c.in, c.none, c.query, c.queried)
		if p != c.path || (b != nil) != c.body {
			t.Errorf("%s: %s %v", c.name, p, b)
		}
	}
}

func TestAskedError(t *testing.T) {
	if err := askedError(nil); err != nil {
		t.Errorf("nothing asked: %v", err)
	}
	var e *Error
	err := askedError(&PersonRequest{ID: "r1", URL: "https://whisk.run/o/acme/requests/r1", Summary: []string{"Delete the secret OLD_KEY from the business"}})
	if !errors.As(err, &e) || e.Code != "NEEDS_HUMAN" || e.Details["request_id"] != "r1" || e.Details["url"] != "https://whisk.run/o/acme/requests/r1" {
		t.Errorf("%v", err)
	}
}
