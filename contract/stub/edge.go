package stub

import (
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"unicode"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/platformpage"
)

type identity struct {
	UserID   string
	Email    string
	Name     string
	Groups   []string
	Roles    []string
	Audience string
}

const sessionCookie = "whisk_stub_session"

type edge struct {
	stub  *stub
	proxy *httputil.ReverseProxy
}

func safeReturn(ret string) string {
	if ret == "" || !strings.HasPrefix(ret, "/") || strings.HasPrefix(ret, "//") || strings.HasPrefix(ret, `/\`) || strings.ContainsFunc(ret, unicode.IsControl) {
		return "/"
	}
	return ret
}

const hostPrefix = "__Host-"

func foreignRead(method, site, mode string) bool {
	if mutating(method) {
		return false
	}
	return (site == "same-site" || site == "cross-site") && mode != "" && mode != "navigate"
}

func postsForm(header, contentType string) bool {
	return header == "" && strings.HasPrefix(contentType, "application/x-www-form-urlencoded")
}

func whiskHeaderNames(h http.Header) []string {
	return over.Keep(slices.Sorted(maps.Keys(h)), func(name string) bool { return strings.HasPrefix(strings.ToLower(name), "x-whisk-") })
}

func siteDataKept(values []string) string {
	return strings.Join(over.Unique(over.Flat(values, func(v string) []string {
		return over.Flat(strings.Split(v, ","), siteDataDirectives)
	})), ", ")
}

func siteDataDirectives(raw string) []string {
	d := strings.TrimSpace(raw)
	switch strings.ToLower(strings.Trim(d, `"`)) {
	case "", "cookies":
		return nil
	case "*":
		return []string{`"cache"`, `"storage"`, `"executionContexts"`}
	}
	return []string{d}
}

func boundCookies(cookies []string) []string {
	return over.Keep(over.Map(cookies, boundCookie), func(c string) bool { return c != "" })
}

func boundCookie(c string) string {
	parts := strings.Split(c, ";")
	written, value, ok := strings.Cut(parts[0], "=")
	name := strings.TrimSpace(written)
	if !ok || name == "" || strings.EqualFold(hostPrefix+name, "__Host-whisk_session") || strings.EqualFold(name, "__Host-whisk_session") {
		return ""
	}
	attributes := over.Keep(parts[1:], func(p string) bool { a := attributeName(p); return a != "domain" && a != "path" })
	out := strings.Join(slices.Concat([]string{hostPrefix + name + "=" + value}, attributes), ";") + "; Path=/"
	return out + unlessAttribute(parts[1:], "secure", "; Secure") + unlessAttribute(parts[1:], "priority", "; Priority=High")
}

func attributeName(attribute string) string {
	name, _, _ := strings.Cut(attribute, "=")
	return strings.ToLower(strings.TrimSpace(name))
}

func unlessAttribute(attributes []string, name, added string) string {
	if slices.ContainsFunc(attributes, func(p string) bool { return attributeName(p) == name }) {
		return ""
	}
	return added
}

func quarantined(values []string) (string, []string) {
	pairs := over.Flat(values, func(v string) []string { return over.Map(strings.Split(v, ";"), strings.TrimSpace) })
	kept := over.Keep(over.Map(pairs, keptCookie), func(c string) bool { return c != "" })
	cleared := over.Unique(over.Keep(over.Map(pairs, clearedCookie), func(c string) bool { return c != "" }))
	return strings.Join(kept, "; "), cleared
}

func cookiePair(pair string) (string, string) {
	name, value, _ := strings.Cut(pair, "=")
	return strings.TrimSpace(name), value
}

func keptCookie(pair string) string {
	name, value := cookiePair(pair)
	switch {
	case pair == "":
	case name == sessionCookie:
		return pair
	case strings.HasPrefix(name, hostPrefix) && len(name) > len(hostPrefix):
		return name[len(hostPrefix):] + "=" + value
	}
	return ""
}

func clearedCookie(pair string) string {
	name, _ := cookiePair(pair)
	if pair == "" || name == sessionCookie || strings.HasPrefix(name, hostPrefix) || !cookieToken(name) {
		return ""
	}
	return name + "=; Max-Age=0; Path=/; Secure"
}

func hasAppCookie(cookies []*http.Cookie) bool {
	return slices.ContainsFunc(cookies, func(c *http.Cookie) bool { return c.Name != sessionCookie })
}

func cookieToken(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if c := s[i]; c <= ' ' || c >= 0x7f || strings.IndexByte("()<>@,;:\\\"/[]?={}", c) >= 0 {
			return false
		}
	}
	return true
}

func securityHeaderPairs(preview bool) [][2]string {
	base := [][2]string{
		{"Strict-Transport-Security", "max-age=31536000"},
		{"X-Content-Type-Options", "nosniff"},
		{"Referrer-Policy", "strict-origin-when-cross-origin"},
		{"X-Frame-Options", "SAMEORIGIN"},
		{"Permissions-Policy", "camera=(), microphone=(), geolocation=()"},
		{"Cross-Origin-Opener-Policy", "same-origin"},
		{"Origin-Agent-Cluster", "?1"},
		{"Server", "whisk"},
	}
	if !preview {
		return base
	}
	return slices.Concat(base, [][2]string{{"X-Robots-Tag", "noindex, nofollow"}})
}

func mutating(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	return false
}

func isNavigation(r *http.Request) bool {
	return platformpage.Navigated(r)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func sessionCookieFor(value string, maxAge int) *http.Cookie {
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	return &http.Cookie{Name: sessionCookie, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}

func noIdentityBody() werrors.Body {
	return werrors.New("AUTH_REQUIRED", "The stub was started without --as, so nobody can sign in.", "Restart whisk-stub with --as you@example.com to sign in as that person.", nil)
}

func loginRedirect(requestURI string) string {
	return "/.whisk/login?return=" + url.QueryEscape(requestURI)
}

func pageWanted(r *http.Request) bool {
	return platformpage.PageWanted(r)
}

func errorContentType(page bool) string {
	if page {
		return "text/html; charset=utf-8"
	}
	return "application/json"
}

func errorPage(body werrors.Body) string {
	return fmt.Sprintf("<!doctype html><title>%s</title><main style=\"font-family:system-ui;max-width:40rem;margin:4rem auto\"><h1>%s</h1><p>%s</p><p>%s</p><p><small>%s</small></p></main>",
		html.EscapeString(body.Error.Code), html.EscapeString(body.Error.Code), html.EscapeString(body.Error.Message), html.EscapeString(body.Error.Fix), html.EscapeString(body.Error.Docs))
}
