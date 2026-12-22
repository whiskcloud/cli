package stub

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/over"
)

type emailDNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type emailDomain struct {
	ID            string           `json:"id"`
	Domain        string           `json:"domain"`
	App           string           `json:"app"`
	Status        string           `json:"status"`
	DNSRecords    []emailDNSRecord `json:"dns_records"`
	BounceRate    float64          `json:"bounce_rate"`
	ComplaintRate float64          `json:"complaint_rate"`
	VerifiedAt    *time.Time       `json:"verified_at,omitempty"`
	CheckedAt     *time.Time       `json:"checked_at,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
}

type emailDomains struct {
	mu    sync.Mutex
	items []emailDomain
}

func newEmailDomains() *emailDomains { return &emailDomains{items: []emailDomain{}} }

func stubDomainRecords(domain string) []emailDNSRecord {
	return []emailDNSRecord{
		{Type: "TXT", Name: "resend._domainkey." + domain, Value: "p=MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQC-local-stub"},
		{Type: "MX", Name: "send." + domain, Value: "10 feedback-smtp.eu-west-1.amazonses.com"},
		{Type: "TXT", Name: "send." + domain, Value: "v=spf1 include:amazonses.com ~all"},
	}
}

func stubDomainName(raw string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
	labels := strings.Split(name, ".")
	if len(name) > 253 || len(labels) < 2 {
		return name, false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' || strings.Trim(l, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return name, false
		}
	}
	return name, true
}

func emailDomainAction(method, rest string) (string, string) {
	id, action, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case id == "" && method == http.MethodGet:
		return "list", ""
	case id == "" && method == http.MethodPost:
		return "add", ""
	case id != "" && action == "" && method == http.MethodGet:
		return "get", id
	case id != "" && action == "verify" && method == http.MethodPost:
		return "verify", id
	case id != "" && action == "" && method == http.MethodDelete:
		return "remove", id
	}
	return "unknown", id
}

func ownEmailDomain(name string) bool {
	return slices.ContainsFunc([]string{"whisk.run", "whisk.page"}, func(own string) bool {
		return name == own || strings.HasSuffix(name, "."+own)
	})
}

func emailDomainProblem(raw string) (string, int, *werrors.Body) {
	name, ok := stubDomainName(raw)
	if !ok {
		b := werrors.New("INVALID_REQUEST", "That is not a domain.", "Send the domain your customer sends from, like mail.theirbusiness.com.", map[string]any{"domain": name})
		return name, 400, &b
	}
	if ownEmailDomain(name) {
		b := werrors.New("EMAIL_DOMAIN_TAKEN", name+" is one of Whisk's own domains, so no business can send from it.",
			"Send from a domain your business owns, such as mail.yourbusiness.com.", map[string]any{"domain": name})
		return name, 409, &b
	}
	return name, 0, nil
}

func pendingEmailDomain(id, name, app string, at time.Time) emailDomain {
	return emailDomain{ID: id, Domain: name, App: app, Status: "pending", DNSRecords: stubDomainRecords(name), CreatedAt: at}
}

func checkedEmailDomain(e emailDomain, now time.Time) emailDomain {
	status, verified := checkedStatus(e, &now)
	return emailDomain{ID: e.ID, Domain: e.Domain, App: e.App, Status: status, DNSRecords: e.DNSRecords, BounceRate: e.BounceRate,
		ComplaintRate: e.ComplaintRate, VerifiedAt: verified, CheckedAt: &now, CreatedAt: e.CreatedAt}
}

func checkedStatus(e emailDomain, now *time.Time) (string, *time.Time) {
	if e.Status == "pending" {
		return "verified", now
	}
	return e.Status, e.VerifiedAt
}

func emailDomainsByName(list []emailDomain) []emailDomain {
	sorted := slices.SortedFunc(slices.Values(list), func(a, b emailDomain) int { return cmp.Compare(a.Domain, b.Domain) })
	return append([]emailDomain{}, sorted...)
}

func emailDomainNamed(list []emailDomain, name string) (emailDomain, bool) {
	at := slices.IndexFunc(list, func(e emailDomain) bool { return e.Domain == name })
	if at < 0 {
		return emailDomain{}, false
	}
	return list[at], true
}

func emailDomainByID(list []emailDomain, id string) (emailDomain, bool) {
	at := slices.IndexFunc(list, func(e emailDomain) bool { return e.ID == id })
	if at < 0 {
		return emailDomain{}, false
	}
	return list[at], true
}

func keptEmailDomain(list []emailDomain, made emailDomain, existed bool) []emailDomain {
	if existed {
		return list
	}
	return slices.Concat(list, []emailDomain{made})
}

func replacedEmailDomain(list []emailDomain, next emailDomain, found bool) []emailDomain {
	if !found {
		return list
	}
	return over.Map(list, func(e emailDomain) emailDomain {
		if e.ID == next.ID {
			return next
		}
		return e
	})
}

func withoutEmailDomain(list []emailDomain, id string) []emailDomain {
	return slices.Collect(func(yield func(emailDomain) bool) {
		for _, e := range list {
			if e.ID != id && !yield(e) {
				return
			}
		}
	})
}

func emailDomainNotFound(id string) werrors.Body {
	return werrors.New("NOT_FOUND", "The sending domain was not found.", "List the app's sending domains and use an id from there.", map[string]any{"id": id})
}

func preferred(existing, made emailDomain, existed bool) emailDomain {
	if existed {
		return existing
	}
	return made
}
