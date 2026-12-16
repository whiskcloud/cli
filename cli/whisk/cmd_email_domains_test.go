package whisk

import (
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestEmailDomainName(t *testing.T) {
	cases := map[string]string{
		"mail.acme.com":       "mail.acme.com",
		"  Mail.Acme.COM  ":   "mail.acme.com",
		"@mail.acme.com":      "mail.acme.com",
		"mail.acme.com.":      "mail.acme.com",
		"":                    "",
		" @ ":                 "",
		"orders@mail.acme.io": "orders@mail.acme.io",
	}
	for in, want := range cases {
		if got := emailDomainName(in); got != want {
			t.Errorf("emailDomainName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindEmailDomain(t *testing.T) {
	all := []api.EmailDomain{{ID: "ed_1", Domain: "mail.acme.com"}, {ID: "ed_2", Domain: "acme.com"}, {ID: "ed_3", Domain: "news.acme.com", App: "crm"}}
	cases := []struct {
		name string
		want string
	}{
		{"mail.acme.com", "ed_1"},
		{"MAIL.acme.com.", "ed_1"},
		{"acme.com", "ed_2"},
		{"news.acme.com", "ed_3"},
		{"x.mail.acme.com", ""},
		{"acme", ""},
		{"", ""},
	}
	for _, c := range cases {
		d, ok := findEmailDomain(all, c.name)
		if ok != (c.want != "") || d.ID != c.want {
			t.Errorf("findEmailDomain(%q) = %q, %v; want %q", c.name, d.ID, ok, c.want)
		}
	}
	if _, ok := findEmailDomain(nil, "mail.acme.com"); ok {
		t.Error("found a domain in an empty list")
	}
}

func TestEmailDomainRecords(t *testing.T) {
	pending := api.EmailDomain{Domain: "mail.acme.com", Status: apitypes.EmailDomainPending, DNSRecords: []apitypes.DNSRecord{
		{Type: "CNAME", Name: "abc._domainkey.mail.acme.com", Value: "abc.dkim.amazonses.com", Host: "abc._domainkey.mail"},
		{Type: "TXT", Name: "mail.acme.com", Value: "v=spf1 include:amazonses.com ~all"},
	}}
	verified, paused := pending, pending
	verified.Status, paused.Status = apitypes.EmailDomainVerified, apitypes.EmailDomainPaused
	cases := []struct {
		name string
		d    api.EmailDomain
		want []map[string]string
	}{
		{"pending", pending, []map[string]string{
			{"type": "CNAME", "name": "abc._domainkey.mail.acme.com", "host": "abc._domainkey.mail", "value": "abc.dkim.amazonses.com"},
			{"type": "TXT", "name": "mail.acme.com", "value": "v=spf1 include:amazonses.com ~all"}}},
		{"pending, nothing to publish", api.EmailDomain{Status: apitypes.EmailDomainPending}, []map[string]string{}},
		{"verified", verified, []map[string]string{}},
		{"paused", paused, []map[string]string{}},
	}
	for _, c := range cases {
		if got := emailDomainRecords(c.d); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: emailDomainRecords = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEmailDomainSays(t *testing.T) {
	cases := []struct {
		d    api.EmailDomain
		want string
	}{
		{api.EmailDomain{Domain: "mail.acme.com", Status: apitypes.EmailDomainVerified}, "mail.acme.com is verified: the business's apps send from any address at it."},
		{api.EmailDomain{Domain: "news.client.com", App: "crm", Status: apitypes.EmailDomainVerified}, "news.client.com is verified: crm alone sends from any address at it."},
		{api.EmailDomain{Domain: "mail.acme.com", Status: apitypes.EmailDomainPending}, "mail.acme.com is pending: its DNS records are not verified yet."},
		{api.EmailDomain{Domain: "mail.acme.com", Status: "retired"}, "mail.acme.com is retired."},
		{api.EmailDomain{Domain: "mail.acme.com", Status: apitypes.EmailDomainPaused, BounceRate: 0.062, ComplaintRate: 0.0011},
			"mail.acme.com is paused: nothing is sent from it (bounce rate 6.2%, complaint rate 0.11%). An owner resumes it in the dashboard under Settings, Email, once the cause is fixed."},
	}
	for _, c := range cases {
		if got := emailDomainSays(c.d); got != c.want {
			t.Errorf("emailDomainSays(%s) = %q, want %q", c.d.Status, got, c.want)
		}
	}
}
