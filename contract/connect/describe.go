package connect

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type Use struct {
	Name string   `json:"name"`
	Sent bool     `json:"sent"`
	To   []string `json:"to"`
}

func oneWay(fn string, i int) bool {
	switch fn {
	case "hmac_sha1", "hmac_sha256", "hmac_sha512", "sha1", "sha256", "sha512", "sign":
		return true
	case "jwt":
		return i == 1
	}
	return false
}

func usageOf(d Connection, at urls) []Use {
	reads := over.Flat(placesOf(d, at), readsOf)
	read := over.Table(reads, func(r secretRead) (string, bool) { return r.name, true })
	return over.Map(sortedKeys(read), func(name string) Use { return useOf(name, reads) })
}

type place struct {
	src  string
	host string
	ctx  Context
}

type secretRead struct {
	name    string
	exposed bool
	host    string
}

func placesOf(c Connection, at urls) []place {
	call := Context{Request: true, Token: c.Auth.HasToken()}
	host := at.host(c.URL)
	return slices.Concat(
		placesIn(c.Auth.Headers, host, call),
		placesIn(c.Auth.Query, host, call),
		placesIn(c.Auth.Body, host, Context{Token: c.Auth.HasToken()}),
		signInPlaces(c.Auth.SignIn, at),
		tokenPlaces(c.Auth.Token, at),
	)
}

func placesIn(templates map[string]string, host string, ctx Context) []place {
	return over.Map(sortedKeys(templates), func(k string) place { return place{templates[k], host, ctx} })
}

func signInPlaces(si *SignIn, at urls) []place {
	if si == nil {
		return nil
	}
	th := at.host(si.Token)
	id := place{si.ClientID, th, Context{}}
	if si.ClientSecret == "" {
		return []place{id}
	}
	return []place{id, {si.ClientSecret, th, Context{}}}
}

func tokenPlaces(t *TokenStep, at urls) []place {
	if t == nil {
		return nil
	}
	th := at.host(t.URL)
	return slices.Concat(
		placesIn(t.Headers, th, Context{}),
		placesIn(t.Form, th, Context{}),
		placesIn(t.JSON, th, Context{}),
		revokePlaces(t.Revoke, th),
		logoutPlaces(t.Logout, th),
	)
}

func revokePlaces(r *RevokeStep, host string) []place {
	if r == nil {
		return nil
	}
	return slices.Concat(placesIn(r.Headers, host, Context{Token: true}), placesIn(r.Form, host, Context{Token: true}))
}

func logoutPlaces(l *LogoutStep, host string) []place {
	if l == nil {
		return nil
	}
	return placesIn(l.Headers, host, Context{Token: true})
}

func readsOf(p place) []secretRead {
	t, _, err := ParseTemplate(p.src, p.ctx)
	if err != nil {
		return nil
	}
	return over.Flat(t.parts, func(n node) []secretRead { return walk(n, true, p.host) })
}

func useOf(name string, reads []secretRead) Use {
	sent := over.Keep(reads, func(r secretRead) bool { return r.name == name && r.exposed })
	to := sortedKeys(over.Table(sent, func(r secretRead) (string, bool) { return r.host, true }))
	return Use{Name: name, Sent: len(to) > 0, To: to}
}

func walk(n node, exposed bool, host string) []secretRead {
	switch v := n.(type) {
	case ref:
		if v.path[0] == "secret" {
			return []secretRead{{v.path[1], exposed, host}}
		}
	case call:
		return slices.Concat(over.MapAt(v.args, func(i int, a node) []secretRead {
			return walk(a, exposed && !oneWay(v.fn, i), host)
		})...)
	}
	return nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

type Summary struct {
	Host       string             `json:"host"`
	Port       string             `json:"port"`
	BasePath   string             `json:"base_path"`
	Insecure   bool               `json:"insecure"`
	Pin        string             `json:"pin,omitempty"`
	Keypair    string             `json:"keypair,omitempty"`
	TokenHost  string             `json:"token_host,omitempty"`
	Revokes    bool               `json:"revokes"`
	Operations []SummaryOperation `json:"operations"`
	Secrets    []Use              `json:"secrets"`
	SignsBody  bool               `json:"signs_body"`
	BodyFields []string           `json:"body_fields"`
	AI         *AISummary         `json:"ai,omitempty"`
	SignIn     *SignInSummary     `json:"sign_in,omitempty"`
}

type SummaryOperation struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Verb   string            `json:"verb"`
	Label  string            `json:"label"`
	Body   map[string]string `json:"body,omitempty"`
}

var verbs = map[string]string{"GET": "Read", "HEAD": "Read", "POST": "Create", "PUT": "Replace", "PATCH": "Change", "DELETE": "Delete", "*": "Any method"}

func described(d Connection, at urls) Summary {
	own := addressOf(at[d.URL].u)
	return Summary{
		Host:       own.host,
		Port:       own.port,
		BasePath:   own.basePath,
		Insecure:   own.insecure,
		Pin:        d.Pin,
		Keypair:    keypairSecret(d.Keypair),
		TokenHost:  tokenHostOf(d.Auth, at),
		Revokes:    revokes(d.Auth),
		Operations: over.Map(d.Operations, summaryOf),
		Secrets:    usageOf(d, at),
		SignsBody:  UsesBody(d),
		BodyFields: sortedKeys(d.Auth.Body),
		AI:         describeAI(d.AI),
		SignIn:     describeSignIn(d.Auth.SignIn, at),
	}
}

type address struct {
	host     string
	port     string
	basePath string
	insecure bool
}

func addressOf(u *url.URL) address {
	if u == nil {
		return address{}
	}
	return address{u.Hostname(), portOf(u), cmp.Or(strings.TrimSuffix(u.EscapedPath(), "/"), "/"), u.Scheme != "https"}
}

func portOf(u *url.URL) string {
	if u.Scheme == "https" {
		return cmp.Or(u.Port(), "443")
	}
	return cmp.Or(u.Port(), "80")
}

func keypairSecret(k *Keypair) string {
	if k == nil {
		return ""
	}
	return k.Secret
}

func tokenHostOf(a Auth, at urls) string {
	switch {
	case a.SignIn != nil:
		return at.host(a.SignIn.Token)
	case a.Token != nil:
		return at.host(a.Token.URL)
	}
	return ""
}

func revokes(a Auth) bool {
	switch {
	case a.SignIn != nil:
		return a.SignIn.Revoke != ""
	case a.Token != nil:
		return a.Token.Revoke != nil || a.Token.Logout != nil
	}
	return false
}

func summaryOf(o Operation) SummaryOperation {
	return SummaryOperation{Method: o.Method, Path: o.Path, Verb: verbs[o.Method], Label: o.Name, Body: o.Body}
}

func Upstream(base, path, rawQuery string) (*url.URL, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	out := *u
	joined := strings.TrimSuffix(u.EscapedPath(), "/") + path
	p, err := url.PathUnescape(joined)
	if err != nil {
		return nil, err
	}
	out.Path, out.RawPath = p, joined
	out.RawQuery = rawQuery
	return &out, nil
}

func HostPort(u *url.URL) string {
	return net.JoinHostPort(u.Hostname(), portOf(u))
}
