package connect

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/names"
	"github.com/whisk-run/contract/over"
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
	return Connection{
		URL:     c.URL,
		Pin:     c.Pin,
		Keypair: c.Keypair,
		Auth: Auth{
			Headers: c.Auth.Headers,
			Query:   c.Auth.Query,
			Body:    c.Auth.Body,
			Token:   tokenWithDefaults(c.Auth.Token),
			SignIn:  signInWithDefaults(c.Auth.SignIn),
		},
		Operations: over.Map(c.Operations, operationWithDefaults),
		AI:         c.AI,
	}
}

func tokenWithDefaults(t *TokenStep) *TokenStep {
	if t == nil {
		return nil
	}
	return &TokenStep{
		URL:          t.URL,
		Method:       strings.ToUpper(cmp.Or(t.Method, http.MethodPost)),
		Headers:      t.Headers,
		Form:         t.Form,
		JSON:         t.JSON,
		Field:        cmp.Or(t.Field, DefaultTokenField),
		ExpiresField: cmp.Or(t.ExpiresField, DefaultExpiresField),
		Lifetime:     cmp.Or(t.Lifetime, DefaultLifetime),
		Revoke:       revokeWithDefaults(t.Revoke),
		Logout:       logoutWithDefaults(t.Logout),
		Cookies:      t.Cookies,
	}
}

func revokeWithDefaults(r *RevokeStep) *RevokeStep {
	if r == nil || len(r.Form) > 0 {
		return r
	}
	return &RevokeStep{URL: r.URL, Headers: r.Headers, Form: map[string]string{"token": "{token}", "token_type_hint": "access_token"}}
}

func logoutWithDefaults(l *LogoutStep) *LogoutStep {
	if l == nil {
		return nil
	}
	return &LogoutStep{URL: l.URL, Method: strings.ToUpper(cmp.Or(l.Method, http.MethodPost)), Headers: l.Headers}
}

func signInWithDefaults(s *SignIn) *SignIn {
	if s == nil {
		return nil
	}
	out := s.withDefaults()
	return &out
}

func operationWithDefaults(o Operation) Operation {
	return Operation{Name: o.Name, Method: strings.ToUpper(o.Method), Path: o.Path, Body: o.Body}
}

type checked struct {
	problems []Problem
	secrets  []string
}

func problem(path, format string, a ...any) []Problem {
	return []Problem{{path, fmt.Sprintf(format, a...)}}
}

func problemIf(bad bool, path, format string, a ...any) []Problem {
	if !bad {
		return nil
	}
	return problem(path, format, a...)
}

func found(problems ...[]Problem) checked { return checked{problems: slices.Concat(problems...)} }

func together(cs ...checked) checked {
	return checked{
		problems: over.Flat(cs, func(c checked) []Problem { return c.problems }),
		secrets:  over.Flat(cs, func(c checked) []string { return c.secrets }),
	}
}

func checkedAll[T any](xs []T, check func(T) checked) checked {
	return together(over.Map(xs, check)...)
}

func checkTemplate(path, src string, ctx Context) checked {
	if len(src) > MaxTemplate {
		return found(problem(path, "longer than %d characters", MaxTemplate))
	}
	_, secrets, err := ParseTemplate(src, ctx)
	if err != nil {
		return checked{problem(path, "%s", err.Error()), secrets}
	}
	return checked{secrets: secrets}
}

func checkTemplates(prefix string, templates map[string]string, ctx Context) checked {
	return checkedAll(sortedKeys(templates), func(k string) checked {
		return checkTemplate(prefix+k, templates[k], ctx)
	})
}

func checkHeaders(prefix string, headers map[string]string, ctx Context) checked {
	return checkedAll(sortedKeys(headers), func(k string) checked {
		return together(found(checkHeader(prefix+k, k)), checkTemplate(prefix+k, headers[k], ctx))
	})
}

func checkRead(c Connection, at urls) ([]Problem, []string) {
	recipe := together(
		found(checkAddress(c, at)),
		checkPlacements(c),
		checkSignIn(c, at),
		checkTokenStep(c.Auth.Token, c.Auth.Headers, at),
	)
	all := together(recipe, found(
		checkKeypair(c.Keypair, recipe.secrets),
		checkOperations(c.Operations),
		checkAI(c, at),
	))
	return all.problems, uniq(all.secrets)
}

func checkAddress(c Connection, at urls) []Problem {
	return slices.Concat(checkAddressAt("/url", c.URL, at), pinProblems(c))
}

func pinProblems(c Connection) []Problem {
	return problemIf(c.Pin != "" && (!pinForm.MatchString(c.Pin) || !strings.HasPrefix(c.URL, "https://")), "/pin", "sha256/ and the base64 SHA-256 of the certificate's public key, on an https address")
}

func checkPlacements(c Connection) checked {
	call := Context{Request: true, Token: c.Auth.HasToken()}
	unplaced := c.Auth.Token != nil && len(c.Auth.Headers) == 0 && len(c.Auth.Query) == 0 && len(c.Auth.Body) == 0
	return together(
		found(problemIf(unplaced, "/auth", "the token step's token is never placed; use {token} in a header or query value")),
		checkHeaders("/auth/headers/", c.Auth.Headers, call),
		checkedAll(sortedKeys(c.Auth.Query), func(k string) checked {
			return together(
				found(problemIf(k == "" || strings.ContainsAny(k, "&=#"), "/auth/query/"+k, "a query name may not be empty or contain &, = or #")),
				checkTemplate("/auth/query/"+k, c.Auth.Query[k], call),
			)
		}),
		checkBodyPlacements(c),
	)
}

func checkBodyPlacements(c Connection) checked {
	keys := sortedKeys(c.Auth.Body)
	return together(
		found(
			problemIf(len(c.Auth.Body) > MaxBodyPlacements, "/auth/body", "at most %d body placements", MaxBodyPlacements),
			problemIf(len(c.Auth.Body) > 0 && UsesBody(c), "/auth/body", "a recipe that places values in the body cannot also sign the body"),
		),
		together(over.MapAt(keys, func(i int, k string) checked {
			return checkBodyPlacement(k, keys[:i], c.Auth.Body[k], Context{Token: c.Auth.HasToken()})
		})...),
	)
}

func checkBodyPlacement(k string, before []string, src string, ctx Context) checked {
	p := "/auth/body/" + escapePointer(k)
	return together(
		found(
			checkPointer(p, k),
			over.Flat(before, func(other string) []Problem {
				return problemIf(strings.HasPrefix(k, other+"/"), p, "inside the placement at %s", other)
			}),
		),
		checkTemplate(p, src, ctx),
	)
}

func checkPointer(path, k string) []Problem {
	if _, err := pointer(k); err != nil {
		return problem(path, "%s", err.Error())
	}
	return nil
}

func checkTokenStep(t *TokenStep, callHeaders map[string]string, at urls) checked {
	if t == nil {
		return checked{}
	}
	return together(
		found(checkTokenRequest(*t, at)),
		checkHeaders("/auth/token/headers/", t.Headers, Context{}),
		checkTemplates("/auth/token/form/", t.Form, Context{}),
		checkTemplates("/auth/token/json/", t.JSON, Context{}),
		found(checkKept(*t)),
		checkRevoke(t.Revoke, t.URL, at),
		checkLogout(t.Logout, t.URL, callHeaders, at),
	)
}

func checkTokenRequest(t TokenStep, at urls) []Problem {
	return slices.Concat(checkAddressAt("/auth/token/url", t.URL, at), tokenSendProblems(t))
}

func tokenSendProblems(t TokenStep) []Problem {
	body := len(t.Form) > 0 || len(t.JSON) > 0
	return slices.Concat(
		problemIf(t.Method != http.MethodPost && t.Method != http.MethodGet, "/auth/token/method", "GET or POST"),
		problemIf(len(t.Form) > 0 && len(t.JSON) > 0, "/auth/token", "send form or json, not both"),
		problemIf(t.Method == http.MethodGet && body, "/auth/token", "a GET sends no body; use POST"),
	)
}

func checkKept(t TokenStep) []Problem {
	return slices.Concat(
		problemIf(t.Lifetime < 1 || t.Lifetime > MaxLifetime, "/auth/token/lifetime", "between 1 and %d seconds", MaxLifetime),
		problemIf(len(t.Cookies) > MaxKeptCookies, "/auth/token/cookies", "at most %d cookies", MaxKeptCookies),
		slices.Concat(over.MapAt(t.Cookies, func(i int, n string) []Problem {
			return problemIf(!cookieName.MatchString(n), fmt.Sprintf("/auth/token/cookies/%d", i), "%q is not a cookie name", n)
		})...),
	)
}

func checkOwnHost(path, address, tokenURL string, at urls) []Problem {
	if msg := at.problem(address); msg != "" {
		return problem(path, "%s", msg)
	}
	return problemIf(at.host(address) != at.host(tokenURL), path, "on the token step's own host, %s", at.host(tokenURL))
}

func checkRevoke(r *RevokeStep, tokenURL string, at urls) checked {
	if r == nil {
		return checked{}
	}
	ctx := Context{Token: true}
	return together(
		found(checkOwnHost("/auth/token/revoke/url", r.URL, tokenURL, at)),
		checkHeaders("/auth/token/revoke/headers/", r.Headers, ctx),
		checkTemplates("/auth/token/revoke/form/", r.Form, ctx),
	)
}

func checkLogout(l *LogoutStep, tokenURL string, callHeaders map[string]string, at urls) checked {
	if l == nil {
		return checked{}
	}
	return together(
		found(
			checkOwnHost("/auth/token/logout/url", l.URL, tokenURL, at),
			logoutMethodProblems(l.Method),
		),
		checkLogoutHeaders(l.Headers, callHeaders),
	)
}

func logoutMethodProblems(method string) []Problem {
	return problemIf(method != http.MethodPost && method != http.MethodGet && method != http.MethodDelete, "/auth/token/logout/method", "POST, GET or DELETE")
}

func checkLogoutHeaders(own, callHeaders map[string]string) checked {
	ctx := Context{Token: true}
	switch {
	case len(own) > 0:
		return checkHeaders("/auth/token/logout/headers/", own, ctx)
	case len(callHeaders) == 0:
		return found(problem("/auth/token/logout/headers", "name the headers that carry {token} to the logout"))
	}
	readsCall := slices.ContainsFunc(sortedKeys(callHeaders), func(k string) bool {
		_, _, err := ParseTemplate(callHeaders[k], ctx)
		return err != nil
	})
	return found(problemIf(readsCall, "/auth/token/logout/headers", "the call's headers read the call itself, so name the logout's own"))
}

func checkKeypair(k *Keypair, secrets []string) []Problem {
	switch {
	case k == nil:
		return nil
	case !SecretName.MatchString(k.Secret):
		return problem("/keypair/secret", "a secret name such as NETSUITE_PRIVATE_KEY")
	case !slices.Contains(secrets, k.Secret):
		return problem("/keypair/secret", "the recipe never reads %s; sign with it, for example jwt('ES256', secret.%s, …)", k.Secret, k.Secret)
	}
	return nil
}

func checkOperations(ops []Operation) []Problem {
	twins := earlierTwins(ops)
	return slices.Concat(
		problemIf(len(ops) == 0, "/operations", "name at least one operation the app needs"),
		problemIf(len(ops) > MaxOperations, "/operations", "at most %d operations", MaxOperations),
		slices.Concat(over.MapAt(ops, func(i int, o Operation) []Problem {
			j, dup := twins[i]
			return checkOperation(fmt.Sprintf("/operations/%d", i), o, j, dup)
		})...),
	)
}

func earlierTwins(ops []Operation) map[int]int {
	names := over.Map(ops, func(o Operation) string { return strings.ToLower(o.Name) })
	indexes := over.MapAt(names, func(i int, _ string) int { return i })
	order := slices.SortedStableFunc(slices.Values(indexes), func(a, b int) int { return strings.Compare(names[a], names[b]) })
	return maps.Collect(func(yield func(int, int) bool) {
		for n := range max(len(order)-1, 0) {
			if names[order[n]] == names[order[n+1]] && !yield(order[n+1], order[n]) {
				return
			}
		}
	})
}

func checkOperation(p string, o Operation, twin int, dup bool) []Problem {
	return slices.Concat(
		problemIf(!OperationName.MatchString(o.Name), p+"/name", "plain words a person can read, up to 60 characters"),
		problemIf(dup, p+"/name", "duplicate operation name %s (also /operations/%d)", o.Name, twin),
		problemIf(!slices.Contains(Methods, o.Method), p+"/method", "one of %s", strings.Join(Methods, ", ")),
		problemIf(!strings.HasPrefix(o.Path, "/") || strings.ContainsAny(o.Path, "?# ") || routes.Ambiguous(o.Path), p+"/path", "an absolute path glob without query, spaces or dot segments"),
		checkBodyMatch(p+"/body", o),
	)
}

func checkBodyMatch(path string, o Operation) []Problem {
	if len(o.Body) == 0 {
		return nil
	}
	return slices.Concat(
		problemIf(o.Method == "GET" || o.Method == "HEAD" || o.Method == "*", path, "a call with a body: POST, PUT, PATCH or DELETE"),
		problemIf(len(o.Body) > MaxBodyMatches, path, "at most %d body conditions", MaxBodyMatches),
		over.Flat(sortedKeys(o.Body), func(k string) []Problem { return checkBodyCondition(path, k, o.Body[k]) }),
	)
}

func checkBodyCondition(path, k, v string) []Problem {
	_, err := pointer(k)
	short := problemIf(v == "" || len(v) > MaxBodyMatch, path+"/"+escapePointer(k), "the string the call must hold there, 1 to %d characters", MaxBodyMatch)
	if err != nil {
		return slices.Concat(problem(path, "%q: %s", k, err.Error()), short)
	}
	return short
}

func escapePointer(k string) string {
	return strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
}

func checkHeader(path, k string) []Problem {
	switch {
	case !headerName.MatchString(k):
		return problem(path, "%q is not a header name", k)
	case forbiddenHeaders[textproto.CanonicalMIMEHeaderKey(k)]:
		return problem(path, "the broker sets %s itself", k)
	case strings.HasPrefix(strings.ToLower(k), "x-whisk-"):
		return problem(path, "X-Whisk- headers are the platform's")
	}
	return nil
}

func urlProblem(u *url.URL, err error) string {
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
	d := c.WithDefaults()
	b, _ := json.Marshal(Connection{
		URL:        d.URL,
		Pin:        d.Pin,
		Keypair:    d.Keypair,
		Auth:       d.Auth,
		Operations: slices.SortedFunc(slices.Values(d.Operations), func(a, b Operation) int { return strings.Compare(opKey(a), opKey(b)) }),
		AI:         d.AI.WithoutCap(),
	})
	return string(b)
}

func Hash(c Connection) string {
	sum := sha256.Sum256([]byte(Canonical(c)))
	return hex.EncodeToString(sum[:])
}

func Gaps(granted *Connection, wanted Connection) (recipeChanged bool, newOps []Operation) {
	want := wanted.WithDefaults()
	if granted == nil {
		return true, want.Operations
	}
	g := granted.WithDefaults()
	have := operationKeys(g.Operations)
	changed := g.URL != want.URL || !sameAuth(g.Auth, want.Auth) || !sameAI(g.AI, want.AI)
	return changed, over.Keep(want.Operations, func(o Operation) bool { return !have[opKey(o)] })
}

func operationKeys(ops []Operation) map[string]bool { return over.Set(over.Map(ops, opKey)) }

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
	have := operationKeys(g.Operations)
	ops := over.Keep(r.Operations, func(o Operation) bool { return have[opKey(o)] })
	if len(ops) == 0 {
		return nil
	}
	return &Connection{URL: r.URL, Pin: r.Pin, Keypair: r.Keypair, Auth: r.Auth, Operations: ops, AI: g.AI}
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
	body := over.Map(sortedKeys(o.Body), func(p string) string { return " " + p + "=" + o.Body[p] })
	return o.Method + " " + o.Path + " " + o.Name + strings.Join(body, "")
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
	keys := over.Flat(ops, func(o Operation) []string { return sortedKeys(o.Body) })
	return sortedKeys(over.Table(keys, func(k string) (string, bool) { return k, true }))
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
	return over.Fold(toks, doc, childAt)
}

func childAt(doc any, t string) any {
	switch d := doc.(type) {
	case map[string]any:
		return d[t]
	case []any:
		i, ok := elementAt(d, t)
		if !ok {
			return nil
		}
		return d[i]
	}
	return nil
}

func elementAt(d []any, t string) (int, bool) {
	i, err := strconv.Atoi(t)
	if err != nil || i < 0 || i >= len(d) || strconv.Itoa(i) != t {
		return 0, false
	}
	return i, true
}

type rendered struct {
	key   string
	value string
}

func headerOf(values []rendered) http.Header {
	return over.Table(values, func(r rendered) (string, []string) {
		return textproto.CanonicalMIMEHeaderKey(r.key), []string{r.value}
	})
}

func valuesOf(values []rendered) url.Values {
	return over.Table(values, func(r rendered) (string, []string) { return r.key, []string{r.value} })
}

func overlaid(base, top map[string][]string) map[string][]string {
	return maps.Collect(func(yield func(string, []string) bool) {
		for _, m := range []map[string][]string{base, top} {
			for _, k := range sortedKeys(m) {
				if !yield(k, m[k]) {
					return
				}
			}
		}
	})
}

func (e Env) withoutRequest() Env { return e.withToken(e.Token) }

func (e Env) withToken(token string) Env {
	return Env{Secrets: e.Secrets, Token: token, Now: e.Now, Nonce: e.Nonce, UUID: e.UUID}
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

var ErrBodyNotJSON = errors.New("the body is not a JSON document")

type MissingPlacementError struct{ Pointer string }

func (e *MissingPlacementError) Error() string {
	return "the body has no value at " + e.Pointer + " for the broker to replace"
}

func PlacesBody(c Connection) bool { return len(c.Auth.Body) > 0 }

func pointer(p string) ([]string, error) {
	if !strings.HasPrefix(p, "/") || len(p) > 200 {
		return nil, errors.New("a JSON pointer such as /params/args/2, up to 200 characters")
	}
	toks := strings.Split(p[1:], "/")
	if slices.ContainsFunc(toks, strayTilde) {
		return nil, errors.New("~ is written ~0 and / is written ~1 in a JSON pointer")
	}
	return over.Map(toks, unescapeToken), nil
}

func strayTilde(t string) bool {
	return strings.Count(t, "~") != strings.Count(t, "~0")+strings.Count(t, "~1")
}

func unescapeToken(t string) string {
	return strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
}

func setAt(doc any, toks []string, v string) (any, bool) {
	if len(toks) == 0 {
		return nil, false
	}
	t, rest := toks[0], toks[1:]
	switch d := doc.(type) {
	case map[string]any:
		cur, present := d[t]
		if !present {
			return nil, false
		}
		next, ok := setBelow(cur, rest, v)
		return withField(d, t, next), ok
	case []any:
		n, within := elementAt(d, t)
		if !within {
			return nil, false
		}
		next, ok := setBelow(d[n], rest, v)
		return withElement(d, n, next), ok
	}
	return nil, false
}

func setBelow(doc any, toks []string, v string) (any, bool) {
	if len(toks) == 0 {
		return v, true
	}
	return setAt(doc, toks, v)
}

func withField(d map[string]any, k string, v any) map[string]any {
	return maps.Collect(func(yield func(string, any) bool) {
		for _, key := range sortedKeys(d) {
			if !yield(key, pick(key == k, v, d[key])) {
				return
			}
		}
	})
}

func withElement(d []any, n int, v any) []any {
	return over.MapAt(d, func(i int, old any) any { return pick(i == n, v, old) })
}

func pick(first bool, a, b any) any {
	if first {
		return a
	}
	return b
}

func placed(doc any, done []rendered) (any, error) {
	out := over.Fold(done, placing{doc: doc}, func(p placing, r rendered) placing {
		if p.err != nil {
			return p
		}
		next, err := placeOne(p.doc, r.key, r.value)
		return placing{next, err}
	})
	return out.doc, out.err
}

type placing struct {
	doc any
	err error
}

func placeOne(doc any, k, v string) (any, error) {
	toks, malformed := pointer(k)
	if malformed != nil {
		return nil, malformed
	}
	out, ok := setAt(doc, toks, v)
	if !ok {
		return nil, &MissingPlacementError{Pointer: k}
	}
	return out, nil
}

func oneLine(v string) (string, error) {
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("a rendered value contains a line break")
	}
	return v, nil
}

type renderAttempt struct {
	rendered
	err error
}

func upToFailure(tried []renderAttempt) ([]rendered, error) {
	n := slices.IndexFunc(tried, func(a renderAttempt) bool { return a.err != nil })
	if n < 0 {
		return over.Map(tried, func(a renderAttempt) rendered { return a.rendered }), nil
	}
	return over.Map(tried[:n], func(a renderAttempt) rendered { return a.rendered }), tried[n].err
}

type tokenForm struct {
	templates map[string]string
	kind      string
}

func tokenFormOf(t TokenStep) tokenForm {
	switch {
	case len(t.Form) > 0:
		return tokenForm{t.Form, formType}
	case len(t.JSON) > 0:
		return tokenForm{t.JSON, jsonType}
	}
	return tokenForm{}
}

func (f tokenForm) body(values []rendered) []byte {
	switch f.kind {
	case formType:
		return []byte(valuesOf(values).Encode())
	case jsonType:
		body, _ := json.Marshal(over.Table(values, func(r rendered) (string, string) { return r.key, r.value }))
		return body
	}
	return nil
}

func leavesBodyAlone(c Connection) bool { return !PlacesBody(c) && !MatchesBody(c) }

type TokenRequest struct {
	Method  string
	URL     string
	Headers http.Header
	Body    []byte
}

const (
	formType = "application/x-www-form-urlencoded"
	jsonType = "application/json"
)

func tokenHeaders(h http.Header, contentType string) http.Header {
	typed := withContentType(h, contentType)
	if typed.Get("Accept") != "" {
		return typed
	}
	return overlaid(typed, map[string][]string{"Accept": {"application/json"}})
}

func withContentType(h http.Header, contentType string) http.Header {
	if contentType == "" {
		return h
	}
	return overlaid(h, map[string][]string{"Content-Type": {contentType}})
}

func logoutHeaders(l LogoutStep, a Auth) map[string]string {
	if len(l.Headers) == 0 {
		return a.Headers
	}
	return l.Headers
}

var ErrNoToken = errors.New("the token answer has no token at the named field")

func tokenIn(doc any, field string) string {
	tok, _ := dig(doc, field).(string)
	return tok
}

func keptLifetime(life, fallback int) int {
	if life < 1 {
		return min(fallback, MaxLifetime)
	}
	return min(life, MaxLifetime)
}

func dig(doc any, path string) any {
	return over.Fold(strings.Split(path, "."), doc, func(d any, k string) any {
		m, ok := d.(map[string]any)
		if !ok {
			return nil
		}
		return m[k]
	})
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

func sortedKeys[V any](m map[string]V) []string {
	return append([]string{}, slices.Sorted(maps.Keys(m))...)
}
