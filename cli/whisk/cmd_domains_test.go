package whisk

import (
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestDNSRecords(t *testing.T) {
	bare := api.Domain{Hostname: "lab.example", Kind: apitypes.DomainCustom, TXTRecord: "_whisk-verify.lab.example", TXTValue: "whisk-verify-1", CNAMETarget: "results--acme.whisk.page",
		Records: []apitypes.DNSRecord{{Type: "TXT", Name: "_whisk-verify.lab.example", Value: "whisk-verify-1", Host: "_whisk-verify"}, {Type: "A", Name: "lab.example", Value: "95.217.38.236", Host: "@"}}}
	older := bare
	older.Records = nil
	verified := bare
	verified.Verified = true
	cases := []struct {
		name string
		d    api.Domain
		want []map[string]string
	}{
		{"the API's records", bare, []map[string]string{{"type": "TXT", "name": "_whisk-verify.lab.example", "host": "_whisk-verify", "value": "whisk-verify-1"}, {"type": "A", "name": "lab.example", "host": "@", "value": "95.217.38.236"}}},
		{"an API without records", older, []map[string]string{{"type": "TXT", "name": "_whisk-verify.lab.example", "value": "whisk-verify-1"}, {"type": "CNAME", "name": "lab.example", "value": "results--acme.whisk.page"}}},
		{"verified", verified, []map[string]string{}},
		{"a platform name", api.Domain{Kind: apitypes.DomainPlatform}, []map[string]string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := dnsRecords(c.d)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("dnsRecords = %v, want %v", got, c.want)
			}
			if pointsByAddress(got) != (c.name == "the API's records") {
				t.Errorf("pointsByAddress(%v) = %v", got, pointsByAddress(got))
			}
		})
	}
}

func TestApexAdvice(t *testing.T) {
	byAddress := []map[string]string{{"type": "TXT"}, {"type": "A", "value": "95.217.38.236"}}
	byCNAME := []map[string]string{{"type": "TXT"}, {"type": "CNAME"}}
	flatten := "If its DNS host offers an ALIAS or ANAME record, or CNAME flattening, at the domain itself, pointing it at crm--acme.whisk.page that way is better: it follows the app's address, through its CDN while that is on."
	bareWords := "A bare domain such as example.com cannot have a CNAME: point it with A (IPv4) or AAAA (IPv6) records to 95.217.38.236, 2a01:4f9::1 instead."
	cases := []struct {
		name    string
		d       api.Domain
		records []map[string]string
		want    []string
	}{
		{"a bare domain", api.Domain{Addresses: []string{"95.217.38.236"}, ApexTarget: "crm--acme.whisk.page"}, byAddress, []string{flatten}},
		{"a bare domain without an apex target", api.Domain{Addresses: []string{"95.217.38.236"}}, byAddress, nil},
		{"a name with a CNAME", api.Domain{Addresses: []string{"95.217.38.236", "2a01:4f9::1"}, ApexTarget: "crm--acme.whisk.page"}, byCNAME,
			[]string{bareWords, "Where" + flatten[2:]}},
		{"a name with a CNAME, no apex target", api.Domain{Addresses: []string{"95.217.38.236", "2a01:4f9::1"}}, byCNAME, []string{bareWords}},
		{"nothing to say", api.Domain{}, byCNAME, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := apexAdvice(c.d, c.records); !reflect.DeepEqual(got, c.want) {
				t.Errorf("apexAdvice = %q, want %q", got, c.want)
			}
		})
	}
}

func TestMainDomain(t *testing.T) {
	cases := []struct {
		name      string
		all       []api.Domain
		main      string
		answering bool
	}{
		{"none", []api.Domain{{Hostname: "acme.com", Kind: apitypes.DomainCustom, Status: apitypes.DomainActive}}, "", false},
		{"live", []api.Domain{{Hostname: "www.acme.com"}, {Hostname: "acme.com", Main: true, Status: apitypes.DomainActive}}, "acme.com", true},
		{"waiting", []api.Domain{{Hostname: "acme.com", Main: true, Status: apitypes.DomainPendingCertificate}}, "acme.com", false},
	}
	for _, c := range cases {
		if main, live := mainDomain(c.all); main != c.main || live != c.answering {
			t.Errorf("%s: mainDomain = %q, %v; want %q, %v", c.name, main, live, c.main, c.answering)
		}
	}
}

func TestFindDomain(t *testing.T) {
	all := []api.Domain{{ID: "dom1", Hostname: "jobs.acme.example"}, {ID: "dom2", Hostname: "www.acme.example"}}
	for host, want := range map[string]string{"jobs.acme.example": "dom1", "WWW.Acme.Example": "dom2", "other.example": ""} {
		got, ok := findDomain(all, host)
		if got.ID != want || ok != (want != "") {
			t.Errorf("findDomain(%q) = %q %v", host, got.ID, ok)
		}
	}
}
