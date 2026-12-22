package connect

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
)

type Template struct {
	src   string
	parts []node
}

func (t Template) String() string { return t.src }

type Context struct {
	Request bool
	Token   bool
}

type Env struct {
	Secrets map[string]string
	Request *Request
	Token   string
	Now     time.Time
	Nonce   string
	UUID    string
}

type Request struct {
	Method string
	URL    string
	Host   string
	Path   string
	Query  string
	Body   []byte
}

func envOf(secrets map[string]string, req *Request, token string, now time.Time, b [32]byte) Env {
	u := slices.Concat(b[16:22], []byte{(b[22] & 0x0f) | 0x40, b[23], (b[24] & 0x3f) | 0x80}, b[25:])
	id := hex.EncodeToString(u)
	return Env{
		Secrets: secrets, Request: req, Token: token, Now: now.UTC(),
		Nonce: hex.EncodeToString(b[:16]),
		UUID:  id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:],
	}
}

type value struct {
	b      []byte
	num    int64
	isNum  bool
	isJSON bool
}

func str(s string) value     { return value{b: []byte(s)} }
func (v value) text() string { return string(v.bytes()) }
func (v value) bytes() []byte {
	if v.isNum {
		return []byte(strconv.FormatInt(v.num, 10))
	}
	return v.b
}

type node interface {
	eval(Env) (value, error)
}

type lit struct{ v value }

func (l lit) eval(Env) (value, error) { return l.v, nil }

type ref struct{ path []string }

type call struct {
	fn   string
	args []node
}

type piece struct {
	part    node
	secrets []string
	next    int
	err     error
}

func ParseTemplate(src string, ctx Context) (Template, []string, error) {
	pieces := over.Unfold(0, func(at int) (piece, int, bool) {
		if at >= len(src) {
			return piece{}, at, false
		}
		p := pieceAt(src, at, ctx)
		return p, p.next, true
	})
	if n := len(pieces); n > 0 && pieces[n-1].err != nil {
		return Template{}, nil, pieces[n-1].err
	}
	parts := over.Flat(pieces, func(p piece) []node { return []node{p.part} })
	secrets := over.Flat(pieces, func(p piece) []string { return p.secrets })
	if err := checkJWTs(parts, secrets); err != nil {
		return Template{}, nil, err
	}
	return Template{src: src, parts: parts}, uniq(secrets), nil
}

func pieceAt(src string, at int, ctx Context) piece {
	switch {
	case !bareBrace(src, at):
		end := over.While(at, func(i int) bool { return i < len(src) && !bareBrace(src, i) }, func(i int) int {
			if doubled(src, i) {
				return i + 2
			}
			return i + 1
		})
		text := strings.ReplaceAll(strings.ReplaceAll(src[at:end], "{{", "{"), "}}", "}")
		return piece{part: lit{str(text)}, next: end}
	case src[at] == '}':
		return failed(src, fmt.Errorf("unmatched } at %d; write }} for a literal brace", at))
	}
	end := closing(src, at+1)
	if end < 0 {
		return failed(src, fmt.Errorf("unclosed { at %d", at))
	}
	n, secrets, err := parseWhole(src[at+1:end], ctx)
	if err != nil {
		return failed(src, fmt.Errorf("in {%s}: %w", src[at+1:end], err))
	}
	return piece{part: n, secrets: secrets, next: end + 1}
}

func failed(src string, err error) piece { return piece{next: len(src), err: err} }

func doubled(s string, i int) bool {
	return (s[i] == '{' || s[i] == '}') && i+1 < len(s) && s[i+1] == s[i]
}

func bareBrace(s string, i int) bool { return (s[i] == '{' || s[i] == '}') && !doubled(s, i) }

func parseWhole(src string, ctx Context) (node, []string, error) {
	n, pos, secrets, err := parseExpr(src, 0, ctx)
	if err != nil {
		return nil, nil, err
	}
	if rest := space(src, pos); rest < len(src) {
		return nil, nil, fmt.Errorf("unexpected %q", src[rest:])
	}
	return n, secrets, nil
}

func closing(s string, from int) int {
	end := over.While(from, func(i int) bool { return i < len(s) && s[i] != '}' }, func(i int) int {
		if s[i] == '\'' {
			return quoteStop(s, i+1) + 1
		}
		return i + 1
	})
	if end < len(s) {
		return end
	}
	return -1
}

func quoteStop(s string, from int) int {
	return over.While(from, func(i int) bool { return i < len(s) && s[i] != '\'' }, func(i int) int {
		if s[i] == '\\' {
			return i + 2
		}
		return i + 1
	})
}

func (t Template) Eval(env Env) (string, error) {
	values, err := evaluate(t.parts, env)
	if err != nil {
		return "", err
	}
	return strings.Join(over.Map(values, value.text), ""), nil
}

type evaluated struct {
	v   value
	err error
}

func evaluate(nodes []node, env Env) ([]value, error) {
	results := over.Unfold(0, func(i int) (evaluated, int, bool) {
		if i >= len(nodes) {
			return evaluated{}, i, false
		}
		v, err := nodes[i].eval(env)
		if err != nil {
			return evaluated{err: err}, len(nodes), true
		}
		return evaluated{v: v}, i + 1, true
	})
	if n := len(results); n > 0 && results[n-1].err != nil {
		return nil, results[n-1].err
	}
	return over.Map(results, func(r evaluated) value { return r.v }), nil
}

func (t Template) MarshalJSON() ([]byte, error) { return json.Marshal(t.src) }

func space(src string, from int) int {
	return over.First(from, len(src), func(i int) bool { return src[i] != ' ' && src[i] != '\t' })
}

func parseExpr(src string, from int, ctx Context) (node, int, []string, error) {
	at := space(src, from)
	if at >= len(src) {
		return nil, at, nil, errors.New("empty expression")
	}
	c := src[at]
	switch {
	case c == '\'':
		n, next, err := parseQuoted(src, at)
		return n, next, nil, err
	case isDigit(c) || c == '-':
		n, next, err := parseNumber(src, at)
		return n, next, nil, err
	case isIdent(c):
		end := over.First(at, len(src), func(i int) bool { return !isIdent(src[i]) && !isDigit(src[i]) && src[i] != '.' })
		name, after := src[at:end], space(src, end)
		if after < len(src) && src[after] == '(' {
			return parseCall(src, after, name, ctx)
		}
		n, secrets, err := reference(name, ctx)
		return n, after, secrets, err
	}
	return nil, at, nil, fmt.Errorf("unexpected %q", string(c))
}

func isIdent(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func parseNumber(src string, start int) (node, int, error) {
	end := over.First(start+1, len(src), func(i int) bool { return !isDigit(src[i]) })
	n, err := strconv.ParseInt(src[start:end], 10, 64)
	if err != nil {
		return nil, end, fmt.Errorf("bad number %q", src[start:end])
	}
	return lit{value{num: n, isNum: true}}, end, nil
}

func parseQuoted(src string, quote int) (node, int, error) {
	stop := quoteStop(src, quote+1)
	if stop >= len(src) {
		return nil, stop, errors.New("unclosed quote")
	}
	text := over.Unfold(quote+1, func(i int) (byte, int, bool) {
		switch {
		case i >= stop:
			return 0, i, false
		case src[i] == '\\':
			return escaped(src[i+1]), i + 2, true
		}
		return src[i], i + 1, true
	})
	return lit{str(string(text))}, stop + 1, nil
}

func escaped(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	}
	return c
}

var timeFields = []string{"amz", "date", "http", "rfc3339", "unix", "unix_ms"}

const http1123 = "Mon, 02 Jan 2006 15:04:05 GMT"

func timeValue(field string, t time.Time) value {
	switch field {
	case "unix":
		return value{num: t.Unix(), isNum: true}
	case "unix_ms":
		return value{num: t.UnixMilli(), isNum: true}
	case "rfc3339":
		return str(t.Format(time.RFC3339))
	case "http":
		return str(t.Format(http1123))
	case "amz":
		return str(t.Format("20060102T150405Z"))
	}
	return str(t.Format("20060102"))
}

var requestFields = []string{"body", "host", "method", "path", "query", "url"}

func requestField(field string, r *Request) []byte {
	switch field {
	case "method":
		return []byte(r.Method)
	case "url":
		return []byte(r.URL)
	case "host":
		return []byte(r.Host)
	case "path":
		return []byte(r.Path)
	case "query":
		return []byte(r.Query)
	}
	return r.Body
}

func (t Template) UsesBody() bool { return strings.Contains(t.src, "request.body") }

func reference(name string, ctx Context) (node, []string, error) {
	parts := strings.Split(name, ".")
	bad := func(why string) (node, []string, error) { return nil, nil, fmt.Errorf("%s: %s", name, why) }
	switch parts[0] {
	case "secret":
		if len(parts) != 2 || !SecretName.MatchString(parts[1]) {
			return bad("write secret.NAME with NAME in upper snake case")
		}
		return ref{parts}, []string{parts[1]}, nil
	case "request":
		if !ctx.Request {
			return bad("the request is not available while a token is fetched")
		}
		if len(parts) != 2 || !slices.Contains(requestFields, parts[1]) {
			return bad("one of request.method, request.url, request.host, request.path, request.query, request.body")
		}
	case "time":
		if len(parts) != 2 || !slices.Contains(timeFields, parts[1]) {
			return bad("one of time.unix, time.unix_ms, time.rfc3339, time.http, time.amz, time.date")
		}
	case "nonce", "uuid":
		if len(parts) != 1 {
			return bad("takes no field")
		}
	case "token":
		if !ctx.Token {
			return bad("token needs a token step under auth.token or a sign-in under auth.sign_in, and is not available inside either")
		}
		if len(parts) != 1 {
			return bad("takes no field")
		}
	default:
		return bad("unknown reference; use secret, request, time, nonce, uuid or token")
	}
	return ref{parts}, nil, nil
}

func (r ref) eval(env Env) (value, error) {
	switch r.path[0] {
	case "secret":
		v, ok := env.Secrets[r.path[1]]
		if !ok {
			return value{}, &MissingSecretError{Name: r.path[1]}
		}
		return str(v), nil
	case "request":
		if env.Request == nil {
			return value{}, errors.New("no request")
		}
		return value{b: requestField(r.path[1], env.Request)}, nil
	case "time":
		return timeValue(r.path[1], env.Now), nil
	case "nonce":
		return str(env.Nonce), nil
	case "uuid":
		return str(env.UUID), nil
	case "token":
		return str(env.Token), nil
	}
	return value{}, errors.New("unknown reference")
}

type MissingSecretError struct{ Name string }

func (e *MissingSecretError) Error() string { return e.Name + " has no value" }

type argument struct {
	n       node
	secrets []string
	next    int
	more    bool
	err     error
}

func parseCall(src string, open int, name string, ctx Context) (node, int, []string, error) {
	f, ok := functions[name]
	if !ok {
		return nil, open, nil, fmt.Errorf("unknown function %s; one of %s", name, strings.Join(FunctionNames(), ", "))
	}
	args, next, err := parseArguments(src, space(src, open+1), name, ctx)
	if err != nil {
		return nil, next, nil, err
	}
	nodes := over.Flat(args, func(a argument) []node { return []node{a.n} })
	if err := checkCall(name, f, nodes); err != nil {
		return nil, next, nil, err
	}
	return call{name, nodes}, next, over.Flat(args, func(a argument) []string { return a.secrets }), nil
}

func parseArguments(src string, from int, name string, ctx Context) ([]argument, int, error) {
	if from < len(src) && src[from] == ')' {
		return nil, from + 1, nil
	}
	args := over.Unfold(from, func(at int) (argument, int, bool) {
		if at < 0 {
			return argument{}, at, false
		}
		a := parseArgument(src, at, name, ctx)
		if a.more {
			return a, a.next, true
		}
		return a, -1, true
	})
	last := args[len(args)-1]
	return args, last.next, last.err
}

func parseArgument(src string, from int, name string, ctx Context) argument {
	n, pos, secrets, err := parseExpr(src, from, ctx)
	if err != nil {
		return argument{err: err}
	}
	switch at := space(src, pos); {
	case at >= len(src):
		return argument{err: fmt.Errorf("%s( is not closed", name)}
	case src[at] == ',':
		return argument{n: n, secrets: secrets, next: at + 1, more: true}
	case src[at] == ')':
		return argument{n: n, secrets: secrets, next: at + 1}
	}
	return argument{err: fmt.Errorf("expected , or ) in %s(", name)}
}

func checkCall(name string, f function, args []node) error {
	if len(args) < f.min || f.max >= 0 && len(args) > f.max {
		return fmt.Errorf("%s takes %s", name, f.arity())
	}
	if err := checkArguments(name, args); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if name == "jwt" && slices.ContainsFunc(args[2:], func(a node) bool { return reads(a, "request") }) {
		return errors.New("jwt: its claims and key id are the recipe's own; they may read secrets, the time, nonce and uuid, never the request the app sends")
	}
	return nil
}

func checkArguments(name string, args []node) error {
	switch name {
	case "add":
		return numbers(args)
	case "json":
		return pairs(args)
	case "jwt":
		return algorithm(jwtAlgs, args)
	case "sign":
		return algorithm(signAlgs, args)
	}
	return nil
}

const MaxJWTLifetime = 3600

func reads(n node, kind string) bool {
	switch v := n.(type) {
	case ref:
		return v.path[0] == kind
	case call:
		for _, a := range v.args {
			if reads(a, kind) {
				return true
			}
		}
	}
	return false
}

func firstValue(b []byte) []byte {
	var whole struct{}
	var broken *json.SyntaxError
	if errors.As(json.Unmarshal(b, &whole), &broken) {
		return b[:max(broken.Offset-1, 0)]
	}
	return b
}

func jwtExpiry(claims []byte, now time.Time) error {
	var c struct {
		Exp *json.Number `json:"exp"`
	}
	if err := json.Unmarshal(firstValue(claims), &c); err != nil || c.Exp == nil {
		return fmt.Errorf("jwt: its claims need exp, at most %d seconds after time.unix", MaxJWTLifetime)
	}
	exp, err := c.Exp.Int64()
	if err != nil || exp <= now.Unix() || exp > now.Unix()+MaxJWTLifetime {
		return fmt.Errorf("jwt: exp must be after time.unix and at most %d seconds after it", MaxJWTLifetime)
	}
	return nil
}

func checkJWTs(parts []node, secrets []string) error {
	stand := over.Table(secrets, func(s string) (string, string) { return s, "x" })
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	env := Env{Secrets: stand, Request: &Request{}, Token: "x", Now: now, Nonce: "x", UUID: "x"}
	for _, p := range parts {
		if err := checkJWT(p, env); err != nil {
			return err
		}
	}
	return nil
}

func checkJWT(n node, env Env) error {
	c, ok := n.(call)
	if !ok {
		return nil
	}
	for _, a := range c.args {
		if err := checkJWT(a, env); err != nil {
			return err
		}
	}
	if c.fn != "jwt" {
		return nil
	}
	claims, err := c.args[2].eval(env)
	if err != nil {
		return nil
	}
	return jwtExpiry(claims.bytes(), env.Now)
}

func expiryOf(fn string, args []value, now time.Time) error {
	if fn == "jwt" {
		return jwtExpiry(args[2].bytes(), now)
	}
	return nil
}

func named(fn string, v value, err error) (value, error) {
	if err != nil {
		return value{}, fmt.Errorf("%s: %w", fn, err)
	}
	return v, nil
}

type function struct{ min, max int }

func (f function) arity() string {
	switch {
	case f.max < 0:
		return fmt.Sprintf("%d or more arguments", f.min)
	case f.min == f.max:
		return fmt.Sprintf("%d argument%s", f.min, map[bool]string{true: "", false: "s"}[f.min == 1])
	}
	return fmt.Sprintf("%d to %d arguments", f.min, f.max)
}

var functions = map[string]function{
	"hmac_sha1":     {2, 2},
	"hmac_sha256":   {2, 2},
	"hmac_sha512":   {2, 2},
	"sha1":          {1, 1},
	"sha256":        {1, 1},
	"sha512":        {1, 1},
	"base64":        {1, 1},
	"base64url":     {1, 1},
	"hex":           {1, 1},
	"base64_decode": {1, 1},
	"hex_decode":    {1, 1},
	"urlencode":     {1, 1},
	"upper":         {1, 1},
	"lower":         {1, 1},
	"trim":          {1, 1},
	"sort_query":    {1, 1},
	"concat":        {1, -1},
	"basic":         {2, 2},
	"add":           {2, 2},
	"json":          {0, -1},
	"jwt":           {3, 4},
	"sign":          {3, 3},
}

func computed(fn string, a []value) (value, error) {
	switch fn {
	case "sha1":
		// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1
		sum := sha1.Sum(a[0].bytes())
		return value{b: sum[:]}, nil
	case "sha256":
		sum := sha256.Sum256(a[0].bytes())
		return value{b: sum[:]}, nil
	case "sha512":
		sum := sha512.Sum512(a[0].bytes())
		return value{b: sum[:]}, nil
	case "base64":
		return str(base64.StdEncoding.EncodeToString(a[0].bytes())), nil
	case "base64url":
		return str(base64.RawURLEncoding.EncodeToString(a[0].bytes())), nil
	case "hex":
		return str(hex.EncodeToString(a[0].bytes())), nil
	case "base64_decode":
		return decoded(base64Decode(a[0].text()))
	case "hex_decode":
		return decoded(hex.DecodeString(strings.TrimSpace(a[0].text())))
	case "urlencode":
		return str(strings.ReplaceAll(url.QueryEscape(a[0].text()), "+", "%20")), nil
	case "upper":
		return str(strings.ToUpper(a[0].text())), nil
	case "lower":
		return str(strings.ToLower(a[0].text())), nil
	case "trim":
		return str(strings.TrimSpace(a[0].text())), nil
	case "sort_query":
		return str(sortQuery(a[0].text())), nil
	case "concat":
		return value{b: slices.Concat(over.Map(a, value.bytes)...)}, nil
	case "basic":
		return str("Basic " + base64.StdEncoding.EncodeToString([]byte(a[0].text()+":"+a[1].text()))), nil
	case "add":
		return sum(a[0], a[1])
	case "json":
		return object(a), nil
	}
	return value{}, errors.New("unknown function")
}

func decoded(b []byte, err error) (value, error) { return value{b: b}, err }

func base64Decode(text string) ([]byte, error) {
	s := strings.TrimRight(strings.TrimSpace(text), "=")
	if d, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return d, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func sum(a, b value) (value, error) {
	x, err := toNum(a)
	if err != nil {
		return value{}, err
	}
	y, yErr := toNum(b)
	if yErr != nil {
		return value{}, yErr
	}
	return value{num: x + y, isNum: true}, nil
}

func object(a []value) value {
	members := over.Map(slices.Collect(slices.Chunk(a[:len(a)/2*2], 2)), func(pair []value) string {
		return string(quotedJSON(pair[0].text())) + ":" + string(encoded(pair[1]))
	})
	return value{b: []byte("{" + strings.Join(members, ",") + "}"), isJSON: true}
}

func encoded(v value) []byte {
	if v.isNum || v.isJSON {
		return v.bytes()
	}
	return quotedJSON(v.text())
}

func quotedJSON(s string) []byte {
	b, _ := json.Marshal(s)
	return b
}

func FunctionNames() []string { return slices.Sorted(maps.Keys(functions)) }

func ReferenceNames() []string {
	prefixed := func(prefix string, keys []string) []string {
		return over.Map(keys, func(k string) string { return prefix + k })
	}
	return slices.Concat([]string{"secret.NAME"}, prefixed("request.", requestFields), prefixed("time.", timeFields),
		[]string{"nonce", "uuid", "token"})
}

func numbers(args []node) error {
	for _, a := range args {
		if l, ok := a.(lit); ok && !l.v.isNum {
			if _, err := strconv.ParseInt(l.v.text(), 10, 64); err != nil {
				return errors.New("takes whole numbers")
			}
		}
	}
	return nil
}

func toNum(v value) (int64, error) {
	if v.isNum {
		return v.num, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v.text()), 10, 64)
	if err != nil {
		return 0, errors.New("takes whole numbers")
	}
	return n, nil
}

func pairs(args []node) error {
	if len(args)%2 != 0 {
		return errors.New("takes name, value pairs")
	}
	return nil
}

var jwtAlgs = map[string]bool{"HS256": true, "HS384": true, "HS512": true, "RS256": true, "RS384": true, "RS512": true, "PS256": true, "ES256": true, "EdDSA": true}
var signAlgs = map[string]bool{"RS256": true, "RS384": true, "RS512": true, "PS256": true, "ES256": true, "EdDSA": true}

func algorithm(known map[string]bool, args []node) error {
	l, ok := args[0].(lit)
	if !ok {
		return errors.New("the algorithm is a quoted name, for example 'RS256'")
	}
	if !known[l.v.text()] {
		return fmt.Errorf("%s is not one of %s", l.v.text(), strings.Join(slices.Sorted(maps.Keys(known)), ", "))
	}
	return nil
}

func unsignedJWT(a []value) (string, string, error) {
	alg := a[0].text()
	header := `{"alg":"` + alg + `","typ":"JWT"` + keyID(a) + "}"
	claims := a[2].bytes()
	if !json.Valid(claims) {
		return "", "", errors.New("claims are not JSON; build them with json(...)")
	}
	return alg, base64.RawURLEncoding.EncodeToString([]byte(header)) + "." + base64.RawURLEncoding.EncodeToString(claims), nil
}

func keyID(a []value) string {
	if len(a) != 4 {
		return ""
	}
	return `,"kid":` + string(quotedJSON(a[3].text()))
}

func rsaHash(alg string) crypto.Hash {
	switch alg {
	case "RS384":
		return crypto.SHA384
	case "RS512":
		return crypto.SHA512
	}
	return crypto.SHA256
}

func macHash(fn string) crypto.Hash {
	switch fn {
	case "hmac_sha1":
		return crypto.SHA1
	case "hmac_sha512":
		return crypto.SHA512
	}
	return crypto.SHA256
}

func rsaKey(alg string, key any) (*rsa.PrivateKey, error) {
	k, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New(alg + " needs an RSA private key")
	}
	return k, nil
}

func pad32(n *big.Int) []byte {
	b := n.Bytes()
	return slices.Concat(make([]byte, 32-len(b)), b)
}

func sortQuery(q string) string {
	if q == "" {
		return ""
	}
	return strings.Join(slices.Sorted(slices.Values(strings.Split(q, "&"))), "&")
}

func uniq(xs []string) []string {
	return append([]string{}, slices.Sorted(slices.Values(over.Unique(xs)))...)
}

func pssOptions(alg string) *rsa.PSSOptions {
	if alg != "PS256" {
		return nil
	}
	return &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}
}
