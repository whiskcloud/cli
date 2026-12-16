package stub

import (
	"strings"
	"testing"
	"time"
)

func TestStubDomainName(t *testing.T) {
	for _, tc := range []struct {
		raw, name string
		ok        bool
	}{
		{" @Mail.Customer.Example ", "mail.customer.example", true},
		{"mail.theirbusiness.com", "mail.theirbusiness.com", true},
		{"not a domain", "not a domain", false},
		{"nodots", "nodots", false},
		{"a..b.com", "a..b.com", false},
		{"-a.example.com", "-a.example.com", false},
		{"a-.example.com", "a-.example.com", false},
		{strings.Repeat("a", 64) + ".example.com", strings.Repeat("a", 64) + ".example.com", false},
		{"under_score.example.com", "under_score.example.com", false},
		{"", "", false},
	} {
		if name, ok := stubDomainName(tc.raw); name != tc.name || ok != tc.ok {
			t.Errorf("stubDomainName(%q) = %q, %v; want %q, %v", tc.raw, name, ok, tc.name, tc.ok)
		}
	}
}

func TestEmailDomainProblem(t *testing.T) {
	for _, tc := range []struct {
		raw, name, code string
		status          int
	}{
		{" @Mail.Customer.Example ", "mail.customer.example", "", 0},
		{"notwhisk.run", "notwhisk.run", "", 0},
		{"not a domain", "not a domain", "INVALID_REQUEST", 400},
		{"mail.whisk.page", "mail.whisk.page", "EMAIL_DOMAIN_TAKEN", 409},
		{"whisk.run", "whisk.run", "EMAIL_DOMAIN_TAKEN", 409},
	} {
		name, status, problem := emailDomainProblem(tc.raw)
		if name != tc.name || status != tc.status || (tc.code == "") != (problem == nil) {
			t.Errorf("emailDomainProblem(%q) = %q, %d, %v; want %q, %d, code %q", tc.raw, name, status, problem, tc.name, tc.status, tc.code)
			continue
		}
		if problem != nil && (problem.Error.Code != tc.code || problem.Error.Fix == "") {
			t.Errorf("emailDomainProblem(%q) = %+v; want %s with a fix", tc.raw, problem.Error, tc.code)
		}
	}
}

func TestEmailDomainAction(t *testing.T) {
	for _, tc := range []struct {
		method, rest, action, id string
	}{
		{"GET", "", "list", ""},
		{"POST", "", "add", ""},
		{"GET", "/01D", "get", "01D"},
		{"POST", "/01D/verify", "verify", "01D"},
		{"DELETE", "/01D", "remove", "01D"},
		{"PUT", "", "unknown", ""},
		{"POST", "/01D", "unknown", "01D"},
		{"GET", "/01D/verify", "unknown", "01D"},
	} {
		if action, id := emailDomainAction(tc.method, tc.rest); action != tc.action || id != tc.id {
			t.Errorf("emailDomainAction(%s %q) = %q %q, want %q %q", tc.method, tc.rest, action, id, tc.action, tc.id)
		}
	}
}

func TestEmailDomainLifecycle(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	later := at.Add(time.Minute)
	made := pendingEmailDomain("01E", "mail.customer.example", "demo", at)
	if made.Status != "pending" || len(made.DNSRecords) != 3 || made.VerifiedAt != nil || made.CheckedAt != nil || made.App != "demo" {
		t.Fatalf("pending = %+v", made)
	}
	spf := false
	for _, r := range made.DNSRecords {
		spf = spf || strings.Contains(r.Value, "v=spf1")
	}
	if !spf {
		t.Errorf("the records carry an SPF line: %+v", made.DNSRecords)
	}
	checked := checkedEmailDomain(made, later)
	if checked.Status != "verified" || checked.VerifiedAt == nil || !checked.VerifiedAt.Equal(later) || checked.CheckedAt == nil || made.Status != "pending" || made.CheckedAt != nil {
		t.Fatalf("checked = %+v from %+v", checked, made)
	}
	again := checkedEmailDomain(checked, later.Add(time.Hour))
	if !again.VerifiedAt.Equal(later) || !again.CheckedAt.Equal(later.Add(time.Hour)) {
		t.Fatalf("a second check keeps when it verified: %+v", again)
	}
}

func TestEmailDomainList(t *testing.T) {
	at := time.Time{}
	a, b := pendingEmailDomain("01A", "b.example.com", "demo", at), pendingEmailDomain("01B", "a.example.com", "demo", at)
	if got := emailDomainsByName(nil); got == nil || len(got) != 0 {
		t.Errorf("an empty list is an empty list, not null: %#v", got)
	}
	both := keptEmailDomain([]emailDomain{a}, b, false)
	if len(keptEmailDomain(both, b, true)) != 2 || len(both) != 2 {
		t.Errorf("an existing name is not added again: %+v", both)
	}
	if got := emailDomainsByName(both); got[0].ID != "01B" {
		t.Errorf("sorted by domain: %+v", got)
	}
	if e, ok := emailDomainNamed(both, "a.example.com"); !ok || e.ID != "01B" {
		t.Errorf("emailDomainNamed = %+v, %v", e, ok)
	}
	if _, ok := emailDomainNamed(both, "nope"); ok {
		t.Error("an unknown name is not found")
	}
	if e, ok := emailDomainByID(both, "01A"); !ok || e.Domain != "b.example.com" {
		t.Errorf("emailDomainByID = %+v, %v", e, ok)
	}
	next := checkedEmailDomain(a, time.Unix(5, 0))
	if got := replacedEmailDomain(both, next, true); got[0].Status != "verified" || got[1].Status != "pending" || both[0].Status != "pending" {
		t.Errorf("replacing changes the match only, and not the original: %+v", got)
	}
	if got := replacedEmailDomain(both, next, false); got[0].Status != "pending" {
		t.Errorf("replacing a missing id changes nothing: %+v", got)
	}
	if got := withoutEmailDomain(both, "01A"); len(got) != 1 || got[0].ID != "01B" || len(both) != 2 {
		t.Errorf("without = %+v", got)
	}
	if got := preferred(a, b, true); got.ID != "01A" {
		t.Errorf("an existing domain is answered as it is: %+v", got)
	}
	if got := preferred(a, b, false); got.ID != "01B" {
		t.Errorf("a new domain is answered as made: %+v", got)
	}
}

func TestEmailDomainNotFoundNamesTheID(t *testing.T) {
	b := emailDomainNotFound("01X")
	if b.Error.Code != "NOT_FOUND" || b.Error.Fix == "" || b.Error.Details["id"] != "01X" {
		t.Errorf("not found = %+v", b.Error)
	}
}
