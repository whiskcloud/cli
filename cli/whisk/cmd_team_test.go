package whisk

import (
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestFindMemberAndGroup(t *testing.T) {
	members := []api.Member{{ID: "m1", Email: "ana@acme.example", Status: "active"}, {ID: "m2", Email: "Bob@acme.example", Status: "active"}, {ID: "m3", Email: "gone@acme.example", Status: "removed"}}
	for email, want := range map[string]string{"ana@acme.example": "m1", "bob@ACME.example": "m2", "gone@acme.example": "", "zed@acme.example": ""} {
		got, ok := findMember(members, email)
		if got.ID != want || ok != (want != "") {
			t.Errorf("findMember(%q) = %q %v", email, got.ID, ok)
		}
	}
	groups := []api.Group{{ID: "g1", Name: "finance"}, {ID: "g2", Name: "Ops"}}
	for name, want := range map[string]string{"finance": "g1", "OPS": "g2", "g2": "g2", "sales": ""} {
		got, ok := findGroup(groups, name)
		if got.ID != want || ok != (want != "") {
			t.Errorf("findGroup(%q) = %q %v", name, got.ID, ok)
		}
	}
}

func TestGrantChanges(t *testing.T) {
	everyone := api.Grant{SubjectKind: apitypes.SubjectEveryone, Audience: apitypes.Audience("team"), Label: "Everyone in the org"}
	bobTeam := api.Grant{SubjectKind: apitypes.SubjectUser, SubjectID: "u2", Audience: apitypes.Audience("team")}
	bobCustomer := api.Grant{SubjectKind: apitypes.SubjectUser, SubjectID: "u2", Audience: apitypes.Audience("customer")}
	have := []api.Grant{everyone}

	if got := withGrant(have, bobTeam); len(got) != 2 || got[1] != bobTeam || len(have) != 1 {
		t.Errorf("a new grant is added to a copy: %v", got)
	}
	if got := withGrant(have, everyone); len(got) != 1 {
		t.Errorf("an existing grant changes nothing: %v", got)
	}
	if got := withGrant([]api.Grant{bobTeam}, bobCustomer); len(got) != 2 {
		t.Errorf("the same person in another audience is a new grant: %v", got)
	}

	both := []api.Grant{everyone, bobTeam, bobCustomer}
	for _, c := range []struct {
		name     string
		g        api.Grant
		audience string
		removed  int
		kept     int
	}{
		{"everyone", everyone, "team", 1, 2},
		{"a person in every audience", bobTeam, "", 2, 1},
		{"a person in one audience", bobTeam, "customer", 1, 2},
		{"nobody with that grant", api.Grant{SubjectKind: apitypes.SubjectGroup, SubjectID: "g1"}, "", 0, 3},
	} {
		kept, removed := withoutSubject(both, c.g, c.audience)
		if removed != c.removed || len(kept) != c.kept {
			t.Errorf("%s: removed %d kept %v", c.name, removed, kept)
		}
	}
	if kept, _ := withoutSubject([]api.Grant{everyone}, everyone, ""); kept == nil || len(kept) != 0 {
		t.Errorf("what is left when nothing is kept is an empty list, not none: %v", kept)
	}
	if len(both) != 3 {
		t.Error("the grants it was given were changed")
	}
}
