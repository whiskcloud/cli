package whisk

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func TestRequestOutcomeByWhomItIsAsked(t *testing.T) {
	base := api.PersonRequest{ID: "r1", URL: "https://whisk.run/o/acme/requests/r1", Summary: []string{"Delete the app crm (crm--acme.whisk.page): it stops at once"}}
	person, owners := base, base
	person.AskedOf, owners.AskedOf = apitypes.AskedOfPerson, apitypes.AskedOfOwners
	cases := map[string]struct {
		p      api.PersonRequest
		status apitypes.PersonRequestStatus
		code   string
		says   string
	}{
		"pending, a person": {person, apitypes.PersonRequestPending, "NEEDS_HUMAN", "It waits 24 hours"},
		"pending, owners":   {owners, apitypes.PersonRequestPending, "NEEDS_HUMAN", "They were emailed a link to approve it, https://whisk.run/o/acme/requests/r1, and it waits 7 days"},
		"expired, a person": {person, apitypes.PersonRequestExpired, "REQUEST_CLOSED", "waited 24 hours"},
		"expired, owners":   {owners, apitypes.PersonRequestExpired, "REQUEST_CLOSED", "waited 7 days"},
		"declined, owners":  {owners, apitypes.PersonRequestDeclined, "REQUEST_CLOSED", "was declined"},
		"approved, owners":  {owners, apitypes.PersonRequestApproved, "", ""},
	}
	for name, c := range cases {
		c.p.Status = c.status
		err := requestOutcome(c.p)
		if c.code == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		oe, ok := errors.AsType[*output.Error](err)
		if !ok || oe.Code != c.code || !strings.Contains(oe.Message+" "+oe.Fix, c.says) {
			t.Errorf("%s: %#v, want %s saying %q", name, err, c.code, c.says)
		}
	}
}

func TestRequestOutcomeFailed(t *testing.T) {
	failed := api.PersonRequest{ID: "r3", Status: apitypes.PersonRequestFailed, Error: &werrors.Detail{Code: "PLAN_LIMIT_MEMBERS", Message: "The Team plan allows 25 people and acme has 25.", Fix: "Upgrade the plan.", Docs: "https://skill.whisk.run/errors/PLAN_LIMIT_MEMBERS"}}
	e, ok := errors.AsType[*output.Error](requestOutcome(failed))
	if !ok || e.Code != "PLAN_LIMIT_MEMBERS" || e.Message != failed.Error.Message || e.Fix != "Upgrade the plan." || e.Docs != failed.Error.Docs {
		t.Errorf("approved but refused by the platform: %+v", e)
	}
	failed.Error = nil
	e, ok = errors.AsType[*output.Error](requestOutcome(failed))
	if !ok || e.Code != "PLATFORM_UNAVAILABLE" || e.Details["request_id"] != "r3" {
		t.Errorf("approved but could not be made: %+v", e)
	}
	if err := requestOutcome(api.PersonRequest{ID: "r1", Status: apitypes.PersonRequestApproved}); err != nil {
		t.Errorf("approved: %v", err)
	}
}

func TestResultInto(t *testing.T) {
	var m api.Member
	p := api.PersonRequest{ID: "r1", Result: json.RawMessage(`{"email":"cara@acme.example","invite_url":"https://whisk.run/invite/tok123"}`)}
	if err := resultInto(p, &m); err != nil || m.Email != "cara@acme.example" || m.InviteURL != "https://whisk.run/invite/tok123" {
		t.Errorf("%v %+v", err, m)
	}
	if err := resultInto(api.PersonRequest{ID: "r2"}, &m); err != nil {
		t.Errorf("no result: %v", err)
	}
	e, ok := errors.AsType[*output.Error](resultInto(api.PersonRequest{ID: "r5", Result: json.RawMessage(`[1]`)}, &m))
	if !ok || e.Code != "PLATFORM_UNAVAILABLE" || !strings.Contains(e.Fix, "whisk requests show r5 --json") {
		t.Errorf("an answer that cannot be read: %+v", e)
	}
}
