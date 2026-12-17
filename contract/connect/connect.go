package connect

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/names"
	"github.com/whisk-run/contract/routes"
)

var (
	Name          = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)
	SecretName    = names.SecretName
	OperationName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ,'()/&-]{0,59}$`)
	headerName    = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]{1,64}$`)
)

var Methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "*"}

var forbiddenHeaders = map[string]bool{"Host": true, "Content-Length": true, "Transfer-Encoding": true, "Connection": true, "Upgrade": true, "Te": true, "Trailer": true, "Proxy-Authorization": true, "Whisk-Service-Token": true}

type Connection struct {
	URL        string      `json:"url"`
	Pin        string      `json:"pin,omitempty"`
	Keypair    *Keypair    `json:"keypair,omitempty"`
	Auth       Auth        `json:"auth"`
	Operations []Operation `json:"operations"`
	AI         *AI         `json:"ai,omitempty"`
}

type Auth struct {
	Headers map[string]string `json:"headers,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
	Body    map[string]string `json:"body,omitempty"`
	Token   *TokenStep        `json:"token,omitempty"`
	SignIn  *SignIn           `json:"sign_in,omitempty"`
}

func (a Auth) HasToken() bool { return a.Token != nil || a.SignIn != nil }

type TokenStep struct {
	URL          string            `json:"url"`
	Method       string            `json:"method,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	Form         map[string]string `json:"form,omitempty"`
	JSON         map[string]string `json:"json,omitempty"`
	Field        string            `json:"field,omitempty"`
	ExpiresField string            `json:"expires_field,omitempty"`
	Lifetime     int               `json:"lifetime,omitempty"`
	Revoke       *RevokeStep       `json:"revoke,omitempty"`
	Logout       *LogoutStep       `json:"logout,omitempty"`
	Cookies      []string          `json:"cookies,omitempty"`
}

type RevokeStep struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Form    map[string]string `json:"form,omitempty"`
}

type LogoutStep struct {
	URL     string            `json:"url"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type Keypair struct {
	Secret string `json:"secret"`
}

type Operation struct {
	Name   string            `json:"name"`
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Body   map[string]string `json:"body,omitempty"`
}

const (
	DefaultTokenField   = "access_token"
	DefaultExpiresField = "expires_in"
	DefaultLifetime     = 300
	MaxLifetime         = 86400
	MaxOperations       = 100
	MaxTemplate         = 2048
	MaxBodyPlacements   = 8
	MaxKeptCookies      = 4
	MaxBodyMatches      = 4
	MaxBodyMatch        = 200
)

var pinForm = regexp.MustCompile(`^sha256/[A-Za-z0-9+/]{43}=$`)

var cookieName = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]{1,64}$`)

type Problem struct {
	Path    string
	Message string
}

func (c Connection) WithDefaults() Connection {
	if c.Auth.Token != nil {
		t := *c.Auth.Token
		if t.Method == "" {
			t.Method = http.MethodPost
		}
		t.Method = strings.ToUpper(t.Method)
		if t.Field == "" {
			t.Field = DefaultTokenField
		}
		if t.ExpiresField == "" {
			t.ExpiresField = DefaultExpiresField
		}
		if t.Lifetime == 0 {
			t.Lifetime = DefaultLifetime
		}
		if t.Revoke != nil && len(t.Revoke.Form) == 0 {
			r := *t.Revoke
			r.Form = map[string]string{"token": "{token}", "token_type_hint": "access_token"}
			t.Revoke = &r
		}
		if t.Logout != nil {
			l := *t.Logout
			if l.Method == "" {
				l.Method = http.MethodPost
			}
			l.Method = strings.ToUpper(l.Method)
			t.Logout = &l
		}
		c.Auth.Token = &t
	}
	if c.Auth.SignIn != nil {
		si := c.Auth.SignIn.withDefaults()
		c.Auth.SignIn = &si
	}
	ops := make([]Operation, len(c.Operations))
	for i, o := range c.Operations {
		o.Method = strings.ToUpper(o.Method)
		ops[i] = o
	}
	c.Operations = ops
	return c
}

func Check(c Connection) ([]Problem, []string) {
	var ps []Problem
	add := func(path, format string, a ...any) { ps = append(ps, Problem{path, fmt.Sprintf(format, a...)}) }
	if msg := checkURL(c.URL); msg != "" {
		add("/url", "%s", msg)
	}
	if c.Pin != "" && (!pinForm.MatchString(c.Pin) || !strings.HasPrefix(c.URL, "https://")) {
		add("/pin", "sha256/ and the base64 SHA-256 of the certificate's public key, on an https address")
	}
	var secrets []string
	tmpl := func(path, src string, ctx Context) {
		if len(src) > MaxTemplate {
			add(path, "longer than %d characters", MaxTemplate)
			return
		}
		_, s, err := ParseTemplate(src, ctx)
		if err != nil {
			add(path, "%s", err.Error())
		}
		secrets = append(secrets, s...)
	}
	call := Context{Request: true, Token: c.Auth.HasToken()}
	if c.Auth.Token != nil && len(c.Auth.Headers) == 0 && len(c.Auth.Query) == 0 && len(c.Auth.Body) == 0 {
		add("/auth", "the token step's token is never placed; use {token} in a header or query value")
	}
	for _, k := range sortedKeys(c.Auth.Headers) {
		checkHeader("/auth/headers/"+k, k, add)
		tmpl("/auth/headers/"+k, c.Auth.Headers[k], call)
	}
	for _, k := range sortedKeys(c.Auth.Query) {
		if k == "" || strings.ContainsAny(k, "&=#") {
			add("/auth/query/"+k, "a query name may not be empty or contain &, = or #")
		}
		tmpl("/auth/query/"+k, c.Auth.Query[k], call)
	}
	if len(c.Auth.Body) > MaxBodyPlacements {
		add("/auth/body", "at most %d body placements", MaxBodyPlacements)
	}
	if len(c.Auth.Body) > 0 && UsesBody(c) {
		add("/auth/body", "a recipe that places values in the body cannot also sign the body")
	}
	bodyKeys := sortedKeys(c.Auth.Body)
	for i, k := range bodyKeys {
		p := "/auth/body/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(k)
		if _, err := pointer(k); err != nil {
			add(p, "%s", err.Error())
		}
		for _, other := range bodyKeys[:i] {
			if strings.HasPrefix(k, other+"/") {
				add(p, "inside the placement at %s", other)
			}
		}
		tmpl(p, c.Auth.Body[k], Context{Token: c.Auth.HasToken()})
	}
	checkSignIn(c, add, tmpl)
	if t := c.Auth.Token; t != nil {
		step := Context{}
		if msg := checkURL(t.URL); msg != "" {
			add("/auth/token/url", "%s", msg)
		}
		if t.Method != http.MethodPost && t.Method != http.MethodGet {
			add("/auth/token/method", "GET or POST")
		}
		if len(t.Form) > 0 && len(t.JSON) > 0 {
			add("/auth/token", "send form or json, not both")
		}
		if t.Method == http.MethodGet && (len(t.Form) > 0 || len(t.JSON) > 0) {
			add("/auth/token", "a GET sends no body; use POST")
		}
		for _, k := range sortedKeys(t.Headers) {
			checkHeader("/auth/token/headers/"+k, k, add)
			tmpl("/auth/token/headers/"+k, t.Headers[k], step)
		}
		for _, k := range sortedKeys(t.Form) {
			tmpl("/auth/token/form/"+k, t.Form[k], step)
		}
		for _, k := range sortedKeys(t.JSON) {
			tmpl("/auth/token/json/"+k, t.JSON[k], step)
		}
		if t.Lifetime < 1 || t.Lifetime > MaxLifetime {
			add("/auth/token/lifetime", "between 1 and %d seconds", MaxLifetime)
		}
		if len(t.Cookies) > MaxKeptCookies {
			add("/auth/token/cookies", "at most %d cookies", MaxKeptCookies)
		}
		for i, n := range t.Cookies {
			if !cookieName.MatchString(n) {
				add(fmt.Sprintf("/auth/token/cookies/%d", i), "%q is not a cookie name", n)
			}
		}
		if r := t.Revoke; r != nil {
			revoke := Context{Token: true}
			if msg := checkURL(r.URL); msg != "" {
				add("/auth/token/revoke/url", "%s", msg)
			} else if hostOf(r.URL) != hostOf(t.URL) {
				add("/auth/token/revoke/url", "on the token step's own host, %s", hostOf(t.URL))
			}
			for _, k := range sortedKeys(r.Headers) {
				checkHeader("/auth/token/revoke/headers/"+k, k, add)
				tmpl("/auth/token/revoke/headers/"+k, r.Headers[k], revoke)
			}
			for _, k := range sortedKeys(r.Form) {
				tmpl("/auth/token/revoke/form/"+k, r.Form[k], revoke)
			}
		}
		if l := t.Logout; l != nil {
			if msg := checkURL(l.URL); msg != "" {
				add("/auth/token/logout/url", "%s", msg)
			} else if hostOf(l.URL) != hostOf(t.URL) {
				add("/auth/token/logout/url", "on the token step's own host, %s", hostOf(t.URL))
			}
			if l.Method != http.MethodPost && l.Method != http.MethodGet && l.Method != http.MethodDelete {
				add("/auth/token/logout/method", "POST, GET or DELETE")
			}
			switch {
			case len(l.Headers) > 0:
				for _, k := range sortedKeys(l.Headers) {
					checkHeader("/auth/token/logout/headers/"+k, k, add)
					tmpl("/auth/token/logout/headers/"+k, l.Headers[k], Context{Token: true})
				}
			case len(c.Auth.Headers) == 0:
				add("/auth/token/logout/headers", "name the headers that carry {token} to the logout")
			default:
				for _, k := range sortedKeys(c.Auth.Headers) {
					if _, _, err := ParseTemplate(c.Auth.Headers[k], Context{Token: true}); err != nil {
						add("/auth/token/logout/headers", "the call's headers read the call itself, so name the logout's own")
						break
					}
				}
			}
		}
	}
	if k := c.Keypair; k != nil {
		switch {
		case !SecretName.MatchString(k.Secret):
			add("/keypair/secret", "a secret name such as NETSUITE_PRIVATE_KEY")
		case !contains(secrets, k.Secret):
			add("/keypair/secret", "the recipe never reads %s; sign with it, for example jwt('ES256', secret.%s, …)", k.Secret, k.Secret)
		}
	}
	if len(c.Operations) == 0 {
		add("/operations", "name at least one operation the app needs")
	}
	if len(c.Operations) > MaxOperations {
		add("/operations", "at most %d operations", MaxOperations)
	}
	seen := map[string]int{}
	for i, o := range c.Operations {
		p := fmt.Sprintf("/operations/%d", i)
		if !OperationName.MatchString(o.Name) {
			add(p+"/name", "plain words a person can read, up to 60 characters")
		}
		if j, dup := seen[strings.ToLower(o.Name)]; dup {
			add(p+"/name", "duplicate operation name %s (also /operations/%d)", o.Name, j)
		}
		seen[strings.ToLower(o.Name)] = i
		if !contains(Methods, o.Method) {
			add(p+"/method", "one of %s", strings.Join(Methods, ", "))
		}
		if !strings.HasPrefix(o.Path, "/") || strings.ContainsAny(o.Path, "?# ") || routes.Ambiguous(o.Path) {
			add(p+"/path", "an absolute path glob without query, spaces or dot segments")
		}
		checkBodyMatch(p+"/body", o, add)
	}
	checkAI(c, add)
	return ps, uniq(secrets)
}

func checkBodyMatch(path string, o Operation, add func(string, string, ...any)) {
	if len(o.Body) == 0 {
		return
	}
	if o.Method == "GET" || o.Method == "HEAD" || o.Method == "*" {
		add(path, "a call with a body: POST, PUT, PATCH or DELETE")
	}
	if len(o.Body) > MaxBodyMatches {
		add(path, "at most %d body conditions", MaxBodyMatches)
	}
	for _, k := range sortedKeys(o.Body) {
		if _, err := pointer(k); err != nil {
			add(path, "%q: %s", k, err.Error())
		}
		if v := o.Body[k]; v == "" || len(v) > MaxBodyMatch {
			add(path+"/"+escapePointer(k), "the string the call must hold there, 1 to %d characters", MaxBodyMatch)
		}
	}
}

func escapePointer(k string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(k) }

func checkHeader(path, k string, add func(string, string, ...any)) {
	switch {
	case !headerName.MatchString(k):
		add(path, "%q is not a header name", k)
	case forbiddenHeaders[textproto.CanonicalMIMEHeaderKey(k)]:
		add(path, "the broker sets %s itself", k)
	case strings.HasPrefix(strings.ToLower(k), "x-whisk-"):
		add(path, "X-Whisk- headers are the platform's")
	}
}

func checkURL(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || !u.IsAbs():
		return "an absolute URL such as https://api.example.com/v1"
	case u.Scheme != "https" && u.Scheme != "http":
		return "https (http only reaches test systems)"
	case u.User != nil:
		return "no user or password in the URL; put credentials in the recipe"
	case u.RawQuery != "" || u.Fragment != "":
		return "no query or fragment; put fixed query values under auth.query"
	case routes.Ambiguous(u.EscapedPath()):
		return "no dot segments in the path"
	case u.Scheme == "https" && !PortAllowed(u.Port()):
		return "port 443 (the default) or 1024 to 65535"
	}
	return ""
}

func PortAllowed(port string) bool {
	if port == "" || port == "443" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1024 && n <= 65535 && strconv.Itoa(n) == port
}

func Secrets(c Connection) []string {
	_, s := Check(c)
	return s
}

func Canonical(c Connection) string {
	c = c.WithDefaults()
	c.AI = c.AI.WithoutCap()
	ops := append([]Operation(nil), c.Operations...)
	sort.Slice(ops, func(i, j int) bool { return opKey(ops[i]) < opKey(ops[j]) })
	c.Operations = ops
	b, _ := json.Marshal(c)
	return string(b)
}

func Hash(c Connection) string {
	sum := sha256.Sum256([]byte(Canonical(c)))
	return hex.EncodeToString(sum[:])
}

func Gaps(granted *Connection, wanted Connection) (recipeChanged bool, newOps []Operation) {
	wanted = wanted.WithDefaults()
	if granted == nil {
		return true, wanted.Operations
	}
	g := granted.WithDefaults()
	recipeChanged = g.URL != wanted.URL || !sameAuth(g.Auth, wanted.Auth) || !sameAI(g.AI, wanted.AI)
	have := map[string]bool{}
	for _, o := range g.Operations {
		have[opKey(o)] = true
	}
	for _, o := range wanted.Operations {
		if !have[opKey(o)] {
			newOps = append(newOps, o)
		}
	}
	return recipeChanged, newOps
}

func Covers(granted *Connection, wanted Connection) bool {
	changed, ops := Gaps(granted, wanted)
	return !changed && len(ops) == 0
}

func Effective(granted *Connection, running Connection) *Connection {
	if granted == nil {
		return nil
	}
	g, r := granted.WithDefaults(), running.WithDefaults()
	if g.URL != r.URL || !sameAuth(g.Auth, r.Auth) || !sameAI(g.AI, r.AI) {
		return nil
	}
	have := map[string]bool{}
	for _, o := range g.Operations {
		have[opKey(o)] = true
	}
	var ops []Operation
	for _, o := range r.Operations {
		if have[opKey(o)] {
			ops = append(ops, o)
		}
	}
	if len(ops) == 0 {
		return nil
	}
	r.Operations = ops
	r.AI = g.AI
	return &r
}

func sameAI(a, b *AI) bool {
	x, _ := json.Marshal(a.WithoutCap())
	y, _ := json.Marshal(b.WithoutCap())
	return string(x) == string(y)
}

func sameAuth(a, b Auth) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func opKey(o Operation) string {
	k := o.Method + " " + o.Path + " " + o.Name
	for _, p := range sortedKeys(o.Body) {
		k += " " + p + "=" + o.Body[p]
	}
	return k
}

func Match(ops []Operation, method, path string, doc any) (Operation, bool) {
	return match(ops, method, path, func(o Operation) bool { return bodyHolds(o, doc) })
}

func MatchScanned(ops []Operation, method, path string, found map[string]string) (Operation, bool) {
	return match(ops, method, path, func(o Operation) bool {
		for k, want := range o.Body {
			if got, ok := found[k]; !ok || got != want {
				return false
			}
		}
		return true
	})
}

func BodyPointers(ops []Operation) []string {
	set := map[string]string{}
	for _, o := range ops {
		for k := range o.Body {
			set[k] = ""
		}
	}
	return sortedKeys(set)
}

func match(ops []Operation, method, path string, holds func(Operation) bool) (Operation, bool) {
	if strings.ContainsAny(path, "?#") || routes.Ambiguous(path) || strings.Contains(strings.ToLower(path), "%2f") || strings.Contains(strings.ToLower(path), "%5c") {
		return Operation{}, false
	}
	for _, o := range ops {
		if (o.Method == "*" || o.Method == method || o.Method == "GET" && method == "HEAD") && routes.Match(o.Path, path) && holds(o) {
			return o, true
		}
	}
	return Operation{}, false
}

func MatchesBody(c Connection) bool {
	for _, o := range c.Operations {
		if len(o.Body) > 0 {
			return true
		}
	}
	return false
}

func bodyHolds(o Operation, doc any) bool {
	if len(o.Body) == 0 {
		return true
	}
	if doc == nil {
		return false
	}
	for k, want := range o.Body {
		toks, err := pointer(k)
		if err != nil {
			return false
		}
		got, ok := valueAt(doc, toks).(string)
		if !ok || got != want {
			return false
		}
	}
	return true
}

func valueAt(doc any, toks []string) any {
	for _, t := range toks {
		switch d := doc.(type) {
		case map[string]any:
			doc = d[t]
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(d) || strconv.Itoa(i) != t {
				return nil
			}
			doc = d[i]
		default:
			return nil
		}
	}
	return doc
}

func DecodeBody(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, ErrBodyNotJSON
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ErrBodyNotJSON
	}
	return doc, nil
}

func EncodeBody(doc any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, ErrBodyNotJSON
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

type Placed struct {
	Headers http.Header
	Query   url.Values
}

func Apply(c Connection, env Env) (Placed, error) {
	ctx := Context{Request: true, Token: c.Auth.HasToken()}
	out := Placed{Headers: http.Header{}, Query: url.Values{}}
	for _, k := range sortedKeys(c.Auth.Headers) {
		v, err := render(c.Auth.Headers[k], ctx, env)
		if err != nil {
			return Placed{}, err
		}
		out.Headers.Set(k, v)
	}
	for _, k := range sortedKeys(c.Auth.Query) {
		v, err := render(c.Auth.Query[k], ctx, env)
		if err != nil {
			return Placed{}, err
		}
		out.Query.Set(k, v)
	}
	return out, nil
}

var ErrBodyNotJSON = errors.New("the body is not a JSON document")

type MissingPlacementError struct{ Pointer string }

func (e *MissingPlacementError) Error() string {
	return "the body has no value at " + e.Pointer + " for the broker to replace"
}

func PlacesBody(c Connection) bool { return len(c.Auth.Body) > 0 }

func PlaceBody(c Connection, env Env, body []byte) ([]byte, error) {
	if !PlacesBody(c) && !MatchesBody(c) {
		return body, nil
	}
	doc, err := DecodeBody(body)
	if err != nil {
		return nil, err
	}
	env.Request = nil
	ctx := Context{Token: c.Auth.HasToken()}
	for _, k := range sortedKeys(c.Auth.Body) {
		v, err := render(c.Auth.Body[k], ctx, env)
		if err != nil {
			return nil, err
		}
		toks, err := pointer(k)
		if err != nil {
			return nil, err
		}
		if !setAt(doc, toks, v) {
			return nil, &MissingPlacementError{Pointer: k}
		}
	}
	return EncodeBody(doc)
}

func pointer(p string) ([]string, error) {
	if !strings.HasPrefix(p, "/") || len(p) > 200 {
		return nil, errors.New("a JSON pointer such as /params/args/2, up to 200 characters")
	}
	toks := strings.Split(p[1:], "/")
	for i, t := range toks {
		if strings.Contains(strings.NewReplacer("~0", "", "~1", "").Replace(t), "~") {
			return nil, errors.New("~ is written ~0 and / is written ~1 in a JSON pointer")
		}
		toks[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(t)
	}
	return toks, nil
}

func setAt(doc any, toks []string, v string) bool {
	for i, t := range toks {
		last := i == len(toks)-1
		switch d := doc.(type) {
		case map[string]any:
			cur, ok := d[t]
			if !ok {
				return false
			}
			if last {
				d[t] = v
				return true
			}
			doc = cur
		case []any:
			n, err := strconv.Atoi(t)
			if err != nil || n < 0 || n >= len(d) || strconv.Itoa(n) != t {
				return false
			}
			if last {
				d[n] = v
				return true
			}
			doc = d[n]
		default:
			return false
		}
	}
	return false
}

type TokenRequest struct {
	Method  string
	URL     string
	Headers http.Header
	Body    []byte
}

func RenderToken(t TokenStep, env Env) (TokenRequest, error) {
	env.Request, env.Token = nil, ""
	ctx := Context{}
	out := TokenRequest{Method: t.Method, URL: t.URL, Headers: http.Header{}}
	for _, k := range sortedKeys(t.Headers) {
		v, err := render(t.Headers[k], ctx, env)
		if err != nil {
			return TokenRequest{}, err
		}
		out.Headers.Set(k, v)
	}
	switch {
	case len(t.Form) > 0:
		f := url.Values{}
		for _, k := range sortedKeys(t.Form) {
			v, err := render(t.Form[k], ctx, env)
			if err != nil {
				return TokenRequest{}, err
			}
			f.Set(k, v)
		}
		out.Body = []byte(f.Encode())
		out.Headers.Set("Content-Type", "application/x-www-form-urlencoded")
	case len(t.JSON) > 0:
		m := map[string]string{}
		for _, k := range sortedKeys(t.JSON) {
			v, err := render(t.JSON[k], ctx, env)
			if err != nil {
				return TokenRequest{}, err
			}
			m[k] = v
		}
		out.Body, _ = json.Marshal(m)
		out.Headers.Set("Content-Type", "application/json")
	}
	if out.Headers.Get("Accept") == "" {
		out.Headers.Set("Accept", "application/json")
	}
	return out, nil
}

func RenderRevoke(r RevokeStep, env Env, token string) (TokenRequest, error) {
	env.Request, env.Token = nil, token
	ctx := Context{Token: true}
	out := TokenRequest{Method: http.MethodPost, URL: r.URL, Headers: http.Header{}}
	for _, k := range sortedKeys(r.Headers) {
		v, err := render(r.Headers[k], ctx, env)
		if err != nil {
			return TokenRequest{}, err
		}
		out.Headers.Set(k, v)
	}
	f := url.Values{}
	for _, k := range sortedKeys(r.Form) {
		v, err := render(r.Form[k], ctx, env)
		if err != nil {
			return TokenRequest{}, err
		}
		f.Set(k, v)
	}
	out.Body = []byte(f.Encode())
	out.Headers.Set("Content-Type", "application/x-www-form-urlencoded")
	return out, nil
}

func RenderLogout(c Connection, env Env, token string) (TokenRequest, error) {
	l := *c.Auth.Token.Logout
	env.Request, env.Token = nil, token
	headers := l.Headers
	if len(headers) == 0 {
		headers = c.Auth.Headers
	}
	out := TokenRequest{Method: l.Method, URL: l.URL, Headers: http.Header{}}
	for _, k := range sortedKeys(headers) {
		v, err := render(headers[k], Context{Token: true}, env)
		if err != nil {
			return TokenRequest{}, err
		}
		out.Headers.Set(k, v)
	}
	return out, nil
}

var ErrNoToken = errors.New("the token answer has no token at the named field")

func ReadToken(t TokenStep, body []byte) (string, int, error) {
	var doc any
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", 0, errors.New("the token answer is not JSON")
	}
	tok, ok := dig(doc, t.Field).(string)
	if !ok || tok == "" {
		return "", 0, ErrNoToken
	}
	life := t.Lifetime
	switch e := dig(doc, t.ExpiresField).(type) {
	case float64:
		life = int(e)
	case string:
		var n int
		if _, err := fmt.Sscanf(e, "%d", &n); err == nil {
			life = n
		}
	}
	if life < 1 {
		life = t.Lifetime
	}
	if life > MaxLifetime {
		life = MaxLifetime
	}
	return tok, life, nil
}

func dig(doc any, path string) any {
	for _, k := range strings.Split(path, ".") {
		m, ok := doc.(map[string]any)
		if !ok {
			return nil
		}
		doc = m[k]
	}
	return doc
}

func render(src string, ctx Context, env Env) (string, error) {
	t, _, err := ParseTemplate(src, ctx)
	if err != nil {
		return "", err
	}
	v, err := t.Eval(env)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("a rendered value contains a line break")
	}
	return v, nil
}

func UsesBody(c Connection) bool {
	for _, v := range c.Auth.Headers {
		if strings.Contains(v, "request.body") {
			return true
		}
	}
	for _, v := range c.Auth.Query {
		if strings.Contains(v, "request.body") {
			return true
		}
	}
	return false
}

func PinFor(c Connection, rawURL string) string {
	if c.Pin == "" || hostOf(rawURL) != hostOf(c.URL) {
		return ""
	}
	return c.Pin
}

func EnvName(name string) string { return "WHISK_CONNECTION_" + strings.ToUpper(name) + "_URL" }

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
