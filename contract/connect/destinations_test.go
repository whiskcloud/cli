package connect

import (
	"slices"
	"testing"
)

func TestDestinations(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    Connection
		want []string
	}{
		{"the address alone", Connection{URL: "https://api.stripe.com/v1"}, []string{"api.stripe.com"}},
		{"a token step on another host", Connection{URL: "https://api.erp.example/v2", Auth: Auth{Token: &TokenStep{URL: "https://login.erp.example/token"}}},
			[]string{"api.erp.example", "login.erp.example"}},
		{"a sign-in's token address, never its authorize page", Connection{URL: "https://api.xero.com", Auth: Auth{SignIn: &SignIn{Authorize: "https://login.xero.com/authorize", Token: "https://identity.xero.com/connect/token"}}},
			[]string{"api.xero.com", "identity.xero.com"}},
		{"one host and port named once", Connection{URL: "https://erp.example:8443/a", Auth: Auth{Token: &TokenStep{URL: "https://erp.example:8443/token"}}}, []string{"erp.example:8443"}},
		{"another port is another place", Connection{URL: "https://erp.example/a", Auth: Auth{Token: &TokenStep{URL: "https://ERP.example:8443/token"}}}, []string{"erp.example", "erp.example:8443"}},
		{"only the host and port of an address", Connection{URL: "https://user@Erp.example:8443?x=1"}, []string{"erp.example:8443"}},
		{"an address that names no host", Connection{URL: "::"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Destinations(tc.c); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
