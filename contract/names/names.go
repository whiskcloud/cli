package names

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

const (
	MaxLabel    = 63
	MaxHostname = 253
	AppSlugMax  = 40
	OrgSlugMax  = 30
	SlugMin     = 3
	hashLength  = 7
)

func ldh(c rune, underscore bool) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || underscore && c == '_'
}

func label(l string, underscore bool) bool {
	return l != "" && len(l) <= MaxLabel && l[0] != '-' && l[len(l)-1] != '-' &&
		strings.IndexFunc(l, func(c rune) bool { return !ldh(c, underscore) }) < 0
}

func Label(l string) bool { return label(l, false) }

func RecordLabel(l string) bool { return label(l, true) }

func Hostname(h string) bool {
	if h == "" || len(h) > MaxHostname || !strings.Contains(h, ".") {
		return false
	}
	labels := strings.Split(h, ".")
	tld := labels[len(labels)-1]
	return strings.ContainsAny(tld, "abcdefghijklmnopqrstuvwxyz") && every(labels, Label)
}

func RecordName(name string) bool {
	if name == "" || len(name) > MaxHostname {
		return false
	}
	labels := strings.Split(name, ".")
	if labels[0] == "*" {
		labels = labels[1:]
	}
	return len(labels) > 0 && every(labels, RecordLabel)
}

func every(ls []string, ok func(string) bool) bool {
	for _, l := range ls {
		if !ok(l) {
			return false
		}
	}
	return true
}

func Slug(s string, most int) bool {
	return len(s) >= SlugMin && len(s) <= most && Label(s) && !strings.Contains(s, "--")
}

func AppSlug(s string) bool { return Slug(s, AppSlugMax) }

func OrgSlug(s string) bool { return Slug(s, OrgSlugMax) }

func Fit(l string, most int) string {
	if len(l) <= most {
		return l
	}
	sum := sha256.Sum256([]byte(l))
	mark := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))[:hashLength]
	keep := strings.TrimRight(l[:max(0, most-hashLength-1)], "-")
	if keep == "" {
		return mark[:min(len(mark), most)]
	}
	return keep + "-" + mark
}

func Join(parts ...string) string { return Fit(strings.Join(parts, "--"), MaxLabel) }
