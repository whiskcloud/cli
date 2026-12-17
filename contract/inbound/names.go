package inbound

import (
	"slices"
	"strings"
)

const (
	MaxNameLength  = 40
	MaxLabelLength = 100
	MaxNames       = 100_000
	AddressPage    = 500
)

type Named struct {
	Name  string
	Label string
}

func ValidName(name string) bool {
	return len(name) <= MaxNameLength && IsSlug(name)
}

func ValidLabel(label string) bool {
	return len(label) <= MaxLabelLength && !strings.ContainsAny(label, "\r\n")
}

func NamedAddress(name, app, org, domain string) string {
	return name + "." + Address(app, org, domain)
}

func Addresses(name, app, org, receiving string, domains []string) []string {
	return append([]string{NamedAddress(name, app, org, receiving)},
		slices.Collect(func(yield func(string) bool) {
			for _, d := range domains {
				if !yield(name + "@" + strings.ToLower(d)) {
					return
				}
			}
		})...)
}

func Resolve(t Target, named []Named) (Target, bool) {
	i := slices.IndexFunc(named, func(n Named) bool { return n.Name == t.Name })
	switch {
	case i >= 0:
		return Target{Address: t.Address, Org: t.Org, App: t.App, Domain: t.Domain, Tag: t.Tag, Name: t.Name, Label: named[i].Label}, true
	case t.Domain == "":
		return t, t.Name == ""
	}
	return t, len(named) == 0
}
