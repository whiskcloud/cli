package stub

import (
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"
)

func TestDomainAction(t *testing.T) {
	for _, tc := range []struct {
		method, rest, action, id string
	}{
		{"GET", "", "list", ""},
		{"GET", "/", "list", ""},
		{"POST", "", "add", ""},
		{"POST", "/01D/verify", "verify", "01D"},
		{"DELETE", "/01D", "remove", "01D"},
		{"GET", "/01D", "unknown", "01D"},
		{"PUT", "", "unknown", ""},
		{"DELETE", "/01D/verify", "unknown", "01D"},
		{"POST", "/01D", "unknown", "01D"},
	} {
		if action, id := domainAction(tc.method, tc.rest); action != tc.action || id != tc.id {
			t.Errorf("domainAction(%s %q) = %q %q, want %q %q", tc.method, tc.rest, action, id, tc.action, tc.id)
		}
	}
}

func TestDomainHost(t *testing.T) {
	for _, tc := range []struct {
		raw, host string
		ok        bool
	}{
		{"Results.Lab.test.", "results.lab.test", true},
		{" app.acme.com ", "app.acme.com", true},
		{"10.0.0.1", "10.0.0.1", false},
		{"nodots", "nodots", false},
		{"-a.example.com", "-a.example.com", false},
		{"x.whisk.page", "x.whisk.page", false},
		{"whisk.run", "whisk.run", false},
		{"app.localhost", "app.localhost", false},
		{"notwhisk.run", "notwhisk.run", true},
		{"", "", false},
	} {
		host, problem := domainHost(tc.raw)
		if host != tc.host || (problem == nil) != tc.ok {
			t.Errorf("domainHost(%q) = %q, %v; want %q, ok %v", tc.raw, host, problem, tc.host, tc.ok)
			continue
		}
		if problem != nil && (problem.Error.Code != "INVALID_REQUEST" || problem.Error.Fix == "") {
			t.Errorf("domainHost(%q) problem %+v lacks its code or fix", tc.raw, problem.Error)
		}
	}
}

func TestPendingAndVerifiedDomain(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	local := pendingDomain("01D", "results.lab.test", "demo.whisk.localhost", "whisk-verify-x", at)
	if local.Status != apitypes.DomainPendingDNS || local.AddedBy != apitypes.DomainAddedByApp || local.Verified || len(local.Records) != 2 ||
		local.Records[0].Type != "TXT" || local.Records[0].Name != "_whisk-verify.results.lab.test" || local.Records[1].Type != "CNAME" || local.Records[1].Value != "demo.whisk.localhost" {
		t.Fatalf("pending = %+v", local)
	}
	done := verifiedDomain(local)
	if !done.Verified || done.Status != apitypes.DomainActive || done.CertStatus != apitypes.CertIssued || len(done.Records) != 0 || done.TXTValue != "" || done.ID != local.ID || !done.CreatedAt.Equal(at) {
		t.Fatalf("verified = %+v", done)
	}
	if len(local.Records) != 2 {
		t.Fatalf("verifying changed the pending domain: %+v", local)
	}
	real := pendingDomain("01E", "results.lab.com", "demo.whisk.localhost", "t", at)
	if got := verifiedDomain(real); got.Verified || got.Status != apitypes.DomainPendingDNS || len(got.Records) != 2 {
		t.Fatalf("a real name stays pending: %+v", got)
	}
	body := unverifiedDomain(real)
	if body.Error.Code != "DOMAIN_UNVERIFIED" || !strings.Contains(body.Error.Message, "results.lab.com") || !strings.Contains(body.Error.Fix, "/domains/01E/verify") {
		t.Fatalf("unverified = %+v", body.Error)
	}
}

func TestDomainList(t *testing.T) {
	at := time.Time{}
	a, b := pendingDomain("01A", "b.example.com", "t", "x", at), pendingDomain("01B", "a.example.com", "t", "x", at)
	if got := domainsByHostname(nil); got == nil || len(got) != 0 {
		t.Errorf("an empty list is an empty list, not null: %#v", got)
	}
	if got := domainsByHostname([]apitypes.Domain{a, b}); got[0].ID != "01B" || got[1].ID != "01A" {
		t.Errorf("sorted by hostname: %+v", got)
	}
	list := []apitypes.Domain{a}
	if !domainTaken(list, "b.example.com") || domainTaken(list, "a.example.com") {
		t.Error("taken names are the listed hostnames")
	}
	if got := keptDomain(list, b, true); len(got) != 1 {
		t.Errorf("a taken name is not added: %+v", got)
	}
	grown := keptDomain(list, b, false)
	if len(grown) != 2 || len(list) != 1 {
		t.Errorf("adding returns a new list: %+v from %+v", grown, list)
	}
	next := verifiedDomain(pendingDomain("01A", "b.test", "t", "x", at))
	if got := replacedDomain(grown, next, true); !got[0].Verified || got[1].Verified || grown[0].Verified {
		t.Errorf("replacing changes only the match, and not the original: %+v", got)
	}
	if got := replacedDomain(grown, next, false); got[0].Verified {
		t.Errorf("a missing id replaces nothing: %+v", got)
	}
	if got, removed := withoutDomain(grown, "01A"); !removed || len(got) != 1 || got[0].ID != "01B" || len(grown) != 2 {
		t.Errorf("remove = %+v, %v", got, removed)
	}
	if got, removed := withoutDomain(grown, "nope"); removed || len(got) != 2 {
		t.Errorf("removing a missing id changes nothing: %+v, %v", got, removed)
	}
	if d, ok := domainByID(grown, "01B"); !ok || d.Hostname != "a.example.com" {
		t.Errorf("domainByID = %+v, %v", d, ok)
	}
	if _, ok := domainByID(grown, "nope"); ok {
		t.Error("a missing id is not found")
	}
}

func TestDomainTargetAndVerification(t *testing.T) {
	if domainTargetOf("Demo") != "demo.whisk.localhost" || domainTargetOf("") != "app.whisk.localhost" {
		t.Error("the CNAME target is the app's lower-cased name, or app")
	}
	for host, want := range map[string]bool{"a.test": true, "a.example": true, "a.com": false, "test": false} {
		if got := stubVerifies(host); got != want {
			t.Errorf("stubVerifies(%q) = %v, want %v", host, got, want)
		}
	}
}
