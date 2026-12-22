package connect

import (
	"net/url"
	"slices"

	"github.com/whisk-run/contract/over"
)

type parsedURL struct {
	u   *url.URL
	err error
}

type urls map[string]parsedURL

func (at urls) problem(raw string) string { return urlProblem(at[raw].u, at[raw].err) }

func (at urls) host(raw string) string {
	if at[raw].err != nil {
		return ""
	}
	return at[raw].u.Hostname()
}

func addressesIn(c Connection) []string {
	return slices.Concat([]string{c.URL}, signInAddresses(c.Auth.SignIn), tokenAddresses(c.Auth.Token))
}

func signInAddresses(s *SignIn) []string {
	if s == nil {
		return nil
	}
	return []string{s.Authorize, s.Token, s.Revoke}
}

func tokenAddresses(t *TokenStep) []string {
	if t == nil {
		return nil
	}
	return slices.Concat([]string{t.URL}, revokeAddresses(t.Revoke), logoutAddresses(t.Logout))
}

func revokeAddresses(r *RevokeStep) []string {
	if r == nil {
		return nil
	}
	return []string{r.URL}
}

func logoutAddresses(l *LogoutStep) []string {
	if l == nil {
		return nil
	}
	return []string{l.URL}
}

func readURLs(c Connection) urls {
	return over.Table(addressesIn(c), func(raw string) (string, parsedURL) {
		u, err := url.Parse(raw)
		return raw, parsedURL{u, err}
	})
}

func Check(c Connection) ([]Problem, []string) { return checkRead(c, readURLs(c)) }

func Usage(c Connection) []Use { return usageOf(c.WithDefaults(), readURLs(c)) }

func Describe(c Connection) Summary {
	d := c.WithDefaults()
	return described(d, readURLs(d))
}
