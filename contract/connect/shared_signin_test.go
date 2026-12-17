package connect

import (
	"slices"
	"testing"
)

func TestSignInKey(t *testing.T) {
	xero := SignIn{Label: "Xero", Authorize: "https://login.xero.com/identity/connect/authorize", Token: "https://identity.xero.com/connect/token",
		ClientID: "{secret.XERO_CLIENT_ID}", Scopes: []string{"accounting.transactions"}}
	payroll := xero
	payroll.Label, payroll.Scopes, payroll.ClientID = "Xero payroll", []string{"payroll.employees"}, "{secret.XERO_ID}"
	other := xero
	other.Token = "https://identity.xero.com/connect/other"
	form := xero
	form.ClientAuth = ClientAuthForm
	prompt := xero
	prompt.Params = map[string]string{"prompt": "consent"}
	for _, c := range []struct {
		name string
		a, b SignIn
		idA  string
		idB  string
		same bool
	}{
		{"the same recipe and client", xero, xero, "c1", "c1", true},
		{"another label, scopes and template for the same client", xero, payroll, "c1", "c1", true},
		{"another client", xero, xero, "c1", "c2", false},
		{"another token address", xero, other, "c1", "c1", false},
		{"another way to send the client", xero, form, "c1", "c1", false},
		{"other parameters", xero, prompt, "c1", "c1", false},
	} {
		if got := SignInKey(c.a, c.idA) == SignInKey(c.b, c.idB); got != c.same {
			t.Errorf("%s: same key %v, want %v", c.name, got, c.same)
		}
	}
}

func TestScopes(t *testing.T) {
	for _, c := range []struct {
		name        string
		asked, want []string
		cover       bool
		joined      []string
	}{
		{"none wanted", []string{"a"}, nil, true, []string{"a"}},
		{"all asked", []string{"a", "b"}, []string{"b"}, true, []string{"a", "b"}},
		{"one more", []string{"a"}, []string{"b", "a"}, false, []string{"a", "b"}},
		{"nothing asked yet", nil, []string{"b"}, false, []string{"b"}},
	} {
		if got := ScopesCover(c.asked, c.want); got != c.cover {
			t.Errorf("%s: cover %v, want %v", c.name, got, c.cover)
		}
		if got := ScopesJoined(c.asked, c.want); !slices.Equal(got, c.joined) {
			t.Errorf("%s: joined %v, want %v", c.name, got, c.joined)
		}
	}
}
