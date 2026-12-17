package connect

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

type signInPlace struct {
	Authorize  string            `json:"authorize"`
	Token      string            `json:"token"`
	ClientID   string            `json:"client_id"`
	ClientAuth string            `json:"client_auth"`
	Params     map[string]string `json:"params,omitempty"`
}

func SignInKey(s SignIn, clientID string) string {
	d := s.withDefaults()
	b, _ := json.Marshal(signInPlace{Authorize: d.Authorize, Token: d.Token, ClientID: clientID, ClientAuth: d.ClientAuth, Params: d.Params})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func ScopesCover(asked, want []string) bool {
	return !slices.ContainsFunc(want, func(s string) bool { return !slices.Contains(asked, s) })
}

func ScopesJoined(have, want []string) []string {
	if len(want) == 0 {
		return slices.Sorted(slices.Values(have))
	}
	rest := ScopesJoined(have, want[1:])
	if slices.Contains(rest, want[0]) {
		return rest
	}
	return slices.Sorted(slices.Values(slices.Concat(rest, want[:1])))
}

func Asking(s SignIn, scopes []string) SignIn {
	return SignIn{Label: s.Label, Authorize: s.Authorize, Token: s.Token, ClientID: s.ClientID, ClientSecret: s.ClientSecret,
		ClientAuth: s.ClientAuth, Scopes: scopes, Params: s.Params, Revoke: s.Revoke}
}
