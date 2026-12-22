package connect

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type SignIn struct {
	Label        string            `json:"label,omitempty"`
	Authorize    string            `json:"authorize"`
	Token        string            `json:"token"`
	ClientID     string            `json:"client_id"`
	ClientSecret string            `json:"client_secret,omitempty"`
	ClientAuth   string            `json:"client_auth,omitempty"`
	Scopes       []string          `json:"scopes,omitempty"`
	Params       map[string]string `json:"params,omitempty"`
	Revoke       string            `json:"revoke,omitempty"`
}

const (
	ClientAuthBasic = "basic"
	ClientAuthForm  = "form"
)

const (
	MaxScopes       = 50
	MaxScope        = 200
	MaxSignInParams = 4
	MaxParam        = 200
)

var scopeToken = regexp.MustCompile(`^[\x21\x23-\x5B\x5D-\x7E]+$`)

var Label = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .&'()-]{0,39}$`)

var paramName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

var reservedParams = map[string]bool{"response_type": true, "client_id": true, "redirect_uri": true, "scope": true, "state": true, "code_challenge": true, "code_challenge_method": true}

func (s SignIn) withDefaults() SignIn {
	return SignIn{
		Label:        s.Label,
		Authorize:    s.Authorize,
		Token:        s.Token,
		ClientID:     s.ClientID,
		ClientSecret: s.ClientSecret,
		ClientAuth:   strings.ToLower(cmp.Or(s.ClientAuth, ClientAuthBasic)),
		Scopes:       s.Scopes,
		Params:       s.Params,
		Revoke:       s.Revoke,
	}
}

func checkSignIn(c Connection, at urls) checked {
	s := c.Auth.SignIn
	if s == nil {
		return checked{}
	}
	return together(
		found(
			signInPlaceProblems(c.Auth),
			checkAddressAt("/auth/sign_in/authorize", s.Authorize, at),
			checkAddressAt("/auth/sign_in/token", s.Token, at),
			checkSignInRevoke(s, at),
		),
		checkClientID(s.ClientID),
		checkClientSecret(s.ClientSecret),
		found(signInOptionProblems(s)),
	)
}

func signInPlaceProblems(a Auth) []Problem {
	unplaced := len(a.Headers) == 0 && len(a.Query) == 0 && len(a.Body) == 0
	return slices.Concat(
		problemIf(a.Token != nil, "/auth/sign_in", "a connection signs in or has a token step, not both"),
		problemIf(unplaced, "/auth", "the sign-in's token is never placed; use {token} in a header or query value"),
		problemIf(a.SignIn.Label != "" && !Label.MatchString(a.SignIn.Label), "/auth/sign_in/label", "the system's name in plain words, up to 40 characters, such as Xero"),
	)
}

func signInOptionProblems(s *SignIn) []Problem {
	return slices.Concat(
		problemIf(s.ClientAuth != ClientAuthBasic && s.ClientAuth != ClientAuthForm, "/auth/sign_in/client_auth", "basic or form"),
		checkScopes(s.Scopes),
		checkParams(s.Params),
	)
}

func checkAddressAt(path, address string, at urls) []Problem {
	msg := at.problem(address)
	return problemIf(msg != "", path, "%s", msg)
}

func checkSignInRevoke(s *SignIn, at urls) []Problem {
	if s.Revoke == "" {
		return nil
	}
	const path = "/auth/sign_in/revoke"
	if msg := at.problem(s.Revoke); msg != "" {
		return problem(path, "%s", msg)
	}
	return problemIf(at.host(s.Revoke) != at.host(s.Token), path, "on the token address's own host, %s", at.host(s.Token))
}

func checkClientID(id string) checked {
	if strings.TrimSpace(id) == "" {
		return found(problem("/auth/sign_in/client_id", "the client ID of the system's app, such as {secret.XERO_CLIENT_ID}"))
	}
	return checkTemplate("/auth/sign_in/client_id", id, Context{})
}

func checkClientSecret(secret string) checked {
	if secret == "" {
		return checked{}
	}
	return checkTemplate("/auth/sign_in/client_secret", secret, Context{})
}

func checkScopes(scopes []string) []Problem {
	backwards := over.MapAt(scopes, func(i int, _ string) int { return len(scopes) - 1 - i })
	first := over.Table(backwards, func(i int) (string, int) { return scopes[i], i })
	return slices.Concat(
		problemIf(len(scopes) > MaxScopes, "/auth/sign_in/scopes", "at most %d scopes", MaxScopes),
		slices.Concat(over.MapAt(scopes, func(i int, sc string) []Problem {
			path := fmt.Sprintf("/auth/sign_in/scopes/%d", i)
			return slices.Concat(
				problemIf(len(sc) > MaxScope || !scopeToken.MatchString(sc), path, "1 to %d characters without spaces, quotes or backslashes", MaxScope),
				problemIf(first[sc] < i, path, "%s is listed twice", sc),
			)
		})...),
	)
}

func checkParams(params map[string]string) []Problem {
	return slices.Concat(
		problemIf(len(params) > MaxSignInParams, "/auth/sign_in/params", "at most %d parameters", MaxSignInParams),
		over.Flat(sortedKeys(params), func(k string) []Problem { return checkParam(k, params[k]) }),
	)
}

func checkParam(k, v string) []Problem {
	p := "/auth/sign_in/params/" + escapePointer(k)
	value := problemIf(v == "" || len(v) > MaxParam || strings.ContainsAny(v, "\r\n"), p, "a value of 1 to %d characters on one line", MaxParam)
	switch {
	case !paramName.MatchString(k):
		return slices.Concat(problem(p, "a parameter name: letters, digits, _, . and -"), value)
	case reservedParams[k]:
		return slices.Concat(problem(p, "Whisk sets %s itself", k), value)
	}
	return value
}

func SignInHash(c Connection) string {
	if c.Auth.SignIn == nil {
		return ""
	}
	b, _ := json.Marshal(c.Auth.SignIn.withDefaults())
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func AuthorizeURL(s SignIn, clientID, redirect, state, verifier string) string {
	params := over.Table(sortedKeys(s.Params), func(k string) (string, []string) { return k, []string{s.Params[k]} })
	asked := map[string][]string{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"state":                 {state},
		"code_challenge":        {Challenge(verifier)},
		"code_challenge_method": {"S256"},
	}
	return s.Authorize + "?" + url.Values(overlaid(overlaid(params, asked), scopeParam(s.Scopes))).Encode()
}

func scopeParam(scopes []string) map[string][]string {
	if len(scopes) == 0 {
		return nil
	}
	return map[string][]string{"scope": {strings.Join(scopes, " ")}}
}

type Client struct {
	ID     string
	Secret string
}

func SignInRequest(s SignIn, client Client, to string, form url.Values) TokenRequest {
	how := s.withDefaults().ClientAuth
	basic := how == ClientAuthBasic && client.Secret != ""
	sent := overlaid(form, clientFields(client, basic))
	h := overlaid(authorization(client, basic), map[string][]string{"Content-Type": {formType}, "Accept": {"application/json"}})
	return TokenRequest{Method: http.MethodPost, URL: to, Headers: h, Body: []byte(url.Values(sent).Encode())}
}

func clientFields(client Client, basic bool) map[string][]string {
	switch {
	case basic:
		return nil
	case client.Secret == "":
		return map[string][]string{"client_id": {client.ID}}
	}
	return map[string][]string{"client_id": {client.ID}, "client_secret": {client.Secret}}
}

func authorization(client Client, basic bool) map[string][]string {
	if !basic {
		return nil
	}
	pair := url.QueryEscape(client.ID) + ":" + url.QueryEscape(client.Secret)
	return map[string][]string{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(pair))}}
}

func ExchangeForm(code, redirect, verifier string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}}
}

func RenewForm(refresh string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}
}

func RevokeForm(refresh string) url.Values {
	return url.Values{"token": {refresh}, "token_type_hint": {"refresh_token"}}
}

type Signed struct {
	Access    string
	Refresh   string
	ExpiresIn int
	Scopes    []string
}

var ErrNoAccessToken = errors.New("the answer has no access token")

func signedFrom(doc signInAnswer, seconds float64) (Signed, error) {
	if !usableTokens(doc.Access, doc.Refresh) {
		return Signed{}, ErrNoAccessToken
	}
	return Signed{Access: doc.Access, Refresh: doc.Refresh, Scopes: strings.Fields(doc.Scope), ExpiresIn: lifetimeOf(seconds)}, nil
}

type signInAnswer struct {
	Access    string          `json:"access_token"`
	Refresh   string          `json:"refresh_token"`
	ExpiresIn json.RawMessage `json:"expires_in"`
	Scope     string          `json:"scope"`
}

func usableTokens(access, refresh string) bool {
	return access != "" && !strings.ContainsAny(access, "\r\n") && !strings.ContainsAny(refresh, "\r\n")
}

func lifetimeOf(seconds float64) int {
	if seconds > 0 {
		return int(min(seconds, 10*365*86400))
	}
	return 0
}

type TokenError struct {
	Error       string `json:"error,omitempty"`
	Code        string `json:"code,omitempty"`
	Trace       string `json:"trace_id,omitempty"`
	Correlation string `json:"correlation_id,omitempty"`
}

var (
	oauthErrorRe = regexp.MustCompile(`^[a-z_]{1,40}$`)
	aadstsRe     = regexp.MustCompile(`^AADSTS\d{1,9}\b`)
	lookupIDRe   = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

func ReadTokenError(body []byte) TokenError {
	var doc struct {
		Error       any `json:"error"`
		Description any `json:"error_description"`
		Trace       any `json:"trace_id"`
		Correlation any `json:"correlation_id"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return TokenError{}
	}
	keep := func(v any, re *regexp.Regexp) string {
		if s, ok := v.(string); ok && re.MatchString(s) {
			return s
		}
		return ""
	}
	desc, _ := doc.Description.(string)
	return TokenError{Error: keep(doc.Error, oauthErrorRe), Code: aadstsRe.FindString(strings.TrimSpace(desc)),
		Trace: keep(doc.Trace, lookupIDRe), Correlation: keep(doc.Correlation, lookupIDRe)}
}

func (e TokenError) String() string {
	labelled := []struct{ label, v string }{{"", e.Error}, {"", e.Code}, {"correlation id ", e.Correlation}, {"trace id ", e.Trace}}
	parts := over.Keep(labelled, func(p struct{ label, v string }) bool { return p.v != "" })
	return strings.Join(over.Map(parts, func(p struct{ label, v string }) string { return p.label + p.v }), ", ")
}

func (e TokenError) Hint() string {
	switch e.Code {
	case "AADSTS7000215":
		return "Microsoft did not accept the client secret. Check the key holds the secret's Value, not its Secret ID, from the same app registration as the client ID."
	case "AADSTS7000222":
		return "The client secret has expired. Make a new one in the app registration and set it on the app's Keys page."
	case "AADSTS700025", "AADSTS7000218", "AADSTS9002327":
		return "The app registration treats Whisk's callback as a public or single-page client. Add the callback address under the Web platform instead."
	case "AADSTS50011":
		return "Whisk's callback address is not registered with the app. Add it as a redirect address."
	}
	switch e.Error {
	case "invalid_client":
		return "The system did not accept the client ID and secret. Check both keys hold the values from the same app registration, and that the secret has not expired."
	case "unauthorized_client":
		return "The system's app is not allowed to sign people in this way. Check its settings allow the authorization code flow."
	case "invalid_grant":
		return "The system did not accept the sign-in. Sign in again."
	case "invalid_scope":
		return "The system did not accept the permissions the connection asks for. Check the scopes in whisk.yaml."
	}
	return ""
}

func Refused(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusUnauthorized
}

type SignInSummary struct {
	Host    string   `json:"host"`
	Label   string   `json:"label"`
	Scopes  []string `json:"scopes"`
	Revokes bool     `json:"revokes"`
}

func describeSignIn(s *SignIn, at urls) *SignInSummary {
	if s == nil {
		return nil
	}
	h := at.host(s.Authorize)
	return &SignInSummary{Host: h, Label: cmp.Or(s.Label, h), Scopes: append([]string{}, s.Scopes...), Revokes: s.Revoke != ""}
}
