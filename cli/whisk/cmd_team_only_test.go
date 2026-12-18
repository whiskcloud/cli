package whisk

import (
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestOnlyFlags(t *testing.T) {
	cases := map[string]struct {
		who  string
		want subjectFlags
	}{
		"me":       {"me", subjectFlags{User: "owner@acme.example", Audience: "team"}},
		"everyone": {"everyone", subjectFlags{Everyone: true, Audience: "team"}},
		"an email": {"ana@acme.example", subjectFlags{User: "ana@acme.example", Audience: "team"}},
		"a group":  {"Finance", subjectFlags{Group: "Finance", Audience: "team"}},
	}
	for name, c := range cases {
		if got := onlyFlags(c.who, "owner@acme.example", "team"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestAccessRequests(t *testing.T) {
	everyone := api.Grant{SubjectKind: apitypes.SubjectEveryone, Audience: apitypes.AudienceTeam}
	ana := api.Grant{SubjectKind: apitypes.SubjectUser, SubjectID: "u1", Audience: apitypes.AudienceTeam}
	if _, already := grantRequest([]api.Grant{everyone}, ana); already {
		t.Error("a new grant is taken as there already")
	}
	if _, already := grantRequest([]api.Grant{everyone, ana}, ana); !already {
		t.Error("a grant already there is sent again")
	}
	cases := map[string]struct {
		cur      []api.Grant
		audience string
		want     apitypes.AccessRequest
		fails    bool
	}{
		"every audience": {[]api.Grant{everyone, ana}, "", apitypes.AccessRequest{Remove: []api.Grant{{SubjectKind: apitypes.SubjectUser, SubjectID: "u1"}}}, false},
		"one audience":   {[]api.Grant{everyone, ana}, "team", apitypes.AccessRequest{Remove: []api.Grant{{SubjectKind: apitypes.SubjectUser, SubjectID: "u1", Audience: apitypes.AudienceTeam}}}, false},
		"not there":      {[]api.Grant{everyone}, "", apitypes.AccessRequest{Remove: []api.Grant{{SubjectKind: apitypes.SubjectUser, SubjectID: "u1"}}}, true},
	}
	for name, c := range cases {
		got, err := revokeRequest(c.cur, ana, c.audience, "crm")
		if (err != nil) != c.fails || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if revokeSubject(subjectFlags{User: "a@b.co"}).Audience != "team" || revokeSubject(subjectFlags{User: "a@b.co", Audience: "customer"}).Audience != "customer" {
		t.Error("revoke resolves its subject with the wrong audience")
	}
	if onlyNamed(nil) == nil || onlyNamed([]string{"me"}) != nil {
		t.Error("onlyNamed")
	}
}
