package stub

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

type domains struct {
	mu    sync.Mutex
	items []apitypes.Domain
}

func newDomains() *domains { return &domains{items: []apitypes.Domain{}} }

func stubVerifies(hostname string) bool {
	return strings.HasSuffix(hostname, ".test") || strings.HasSuffix(hostname, ".example")
}

func validHostname(h string) bool {
	if len(h) == 0 || len(h) > 253 || !strings.Contains(h, ".") || !strings.ContainsAny(h[strings.LastIndex(h, ".")+1:], "abcdefghijklmnopqrstuvwxyz") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func domainTargetOf(name string) string {
	return cmp.Or(strings.ToLower(name), "app") + ".whisk.localhost"
}

func domainAction(method, rest string) (string, string) {
	id, verb, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case id == "" && method == http.MethodGet:
		return "list", ""
	case id == "" && method == http.MethodPost:
		return "add", ""
	case id != "" && verb == "verify" && method == http.MethodPost:
		return "verify", id
	case id != "" && verb == "" && method == http.MethodDelete:
		return "remove", id
	}
	return "unknown", id
}

func domainHost(raw string) (string, *werrors.Body) {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if !validHostname(host) {
		b := werrors.New("INVALID_REQUEST", "That is not a hostname.", "Pass a hostname like app.acme.com: letters, digits and hyphens, with a non-ASCII name in its xn-- form.", nil)
		return host, &b
	}
	if under(host, "whisk.run") || under(host, "whisk.page") || under(host, "localhost") {
		b := werrors.New("INVALID_REQUEST", host+" is one of Whisk's own names, not a domain you own.", "Pass a hostname on a domain you control, like app.acme.com.", nil)
		return host, &b
	}
	return host, nil
}

func under(host, domain string) bool { return host == domain || strings.HasSuffix(host, "."+domain) }

func domainTaken(list []apitypes.Domain, host string) bool {
	return slices.ContainsFunc(list, func(d apitypes.Domain) bool { return d.Hostname == host })
}

func pendingDomain(id, host, target, token string, at time.Time) apitypes.Domain {
	return apitypes.Domain{ID: id, Hostname: host, Kind: apitypes.DomainCustom, CertStatus: apitypes.CertPending,
		TXTRecord: "_whisk-verify." + host, TXTValue: token, CNAMETarget: target, Addresses: []string{"127.0.0.1"}, ApexTarget: "domains.whisk.localhost",
		Records: []apitypes.DNSRecord{{Type: "TXT", Name: "_whisk-verify." + host, Value: token}, {Type: "CNAME", Name: host, Value: target}},
		Status:  apitypes.DomainPendingDNS, AddedBy: apitypes.DomainAddedByApp, CreatedAt: at}
}

func verifiedDomain(d apitypes.Domain) apitypes.Domain {
	if !stubVerifies(d.Hostname) {
		return d
	}
	return apitypes.Domain{ID: d.ID, Hostname: d.Hostname, Kind: d.Kind, Verified: true, CertStatus: apitypes.CertIssued, CDN: d.CDN,
		RedirectTo: d.RedirectTo, Main: d.Main, Status: apitypes.DomainActive, AddedBy: d.AddedBy, CertError: d.CertError, CreatedAt: d.CreatedAt}
}

func unverifiedDomain(d apitypes.Domain) werrors.Body {
	return werrors.New("DOMAIN_UNVERIFIED", d.Hostname+" is not verified: the TXT record and a CNAME (or A records) pointing at the app were not found yet.",
		"The local stub reads no DNS: names under .test or .example verify at once, any other answers this. On Whisk, create the records, then POST .../domains/"+d.ID+"/verify again.",
		map[string]any{"hostname": d.Hostname, "records": d.Records, "addresses": d.Addresses, "missing": []string{"TXT", "CNAME"}})
}

func domainsByHostname(list []apitypes.Domain) []apitypes.Domain {
	sorted := slices.SortedFunc(slices.Values(list), func(a, b apitypes.Domain) int { return cmp.Compare(a.Hostname, b.Hostname) })
	return append([]apitypes.Domain{}, sorted...)
}

func domainByID(list []apitypes.Domain, id string) (apitypes.Domain, bool) {
	at := slices.IndexFunc(list, func(d apitypes.Domain) bool { return d.ID == id })
	if at < 0 {
		return apitypes.Domain{}, false
	}
	return list[at], true
}

func keptDomain(list []apitypes.Domain, made apitypes.Domain, taken bool) []apitypes.Domain {
	if taken {
		return list
	}
	return slices.Concat(list, []apitypes.Domain{made})
}

func replacedDomain(list []apitypes.Domain, next apitypes.Domain, found bool) []apitypes.Domain {
	if !found {
		return list
	}
	return slices.Collect(func(yield func(apitypes.Domain) bool) {
		for _, d := range list {
			if d.ID == next.ID {
				d = next
			}
			if !yield(d) {
				return
			}
		}
	})
}

func withoutDomain(list []apitypes.Domain, id string) ([]apitypes.Domain, bool) {
	kept := slices.Collect(func(yield func(apitypes.Domain) bool) {
		for _, d := range list {
			if d.ID != id && !yield(d) {
				return
			}
		}
	})
	return kept, len(kept) != len(list)
}
