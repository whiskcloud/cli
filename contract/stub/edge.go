package stub

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
	"unicode"

	werrors "github.com/whisk-run/contract/errors"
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

func newEdge(s *stub) *edge {
	p := httputil.NewSingleHostReverseProxy(s.upstream)
	p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		s.logf("upstream error: %v", err)
		writeError(w, r, http.StatusBadGateway, werrors.New("PLATFORM_UNAVAILABLE", "The app did not answer: "+err.Error(), "Check that the app is listening on PORT (8080) and that its log shows no crash.", nil))
	}
	p.ModifyResponse = func(resp *http.Response) error {
		bindCookies(resp.Header)
		keepSiteDataLocal(resp.Header)
		return nil
	}
	return &edge{stub: s, proxy: p}
}

func (e *edge) signedIn(r *http.Request) bool {
	if e.stub.identity == nil {
		return false
	}
	c, err := r.Cookie(sessionCookie)
	return err == nil && c.Value == e.stub.sessionValue
}

func (e *edge) challengePassed(r *http.Request) bool {
	payload := r.Header.Get("X-Altcha")
	if payload == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		if err := r.ParseForm(); err == nil {
			payload = r.PostForm.Get("altcha")
		}
	}
	return payload != "" && e.stub.altcha.verify(payload, time.Now())
}

func safeReturn(ret string) string {
	if ret == "" || !strings.HasPrefix(ret, "/") || strings.HasPrefix(ret, "//") || strings.HasPrefix(ret, `/\`) || strings.ContainsFunc(ret, unicode.IsControl) {
		return "/"
	}
	return ret
}

func stripWhiskHeaders(h http.Header) {
	for name := range h {
		if strings.HasPrefix(strings.ToLower(name), "x-whisk-") {
			h.Del(name)
		}
	}
}

const hostPrefix = "__Host-"

func keepSiteDataLocal(h http.Header) {
	values := h.Values("Clear-Site-Data")
	if len(values) == 0 {
		return
	}
	h.Del("Clear-Site-Data")
	var kept []string
	seen := map[string]bool{}
	for _, v := range values {
		for _, d := range strings.Split(v, ",") {
			d = strings.TrimSpace(d)
			adds := []string{d}
			switch strings.ToLower(strings.Trim(d, `"`)) {
			case "", "cookies":
				adds = nil
			case "*":
				adds = []string{`"cache"`, `"storage"`, `"executionContexts"`}
			}
			for _, a := range adds {
				if !seen[a] {
					seen[a] = true
					kept = append(kept, a)
				}
			}
		}
	}
	if len(kept) > 0 {
		h.Set("Clear-Site-Data", strings.Join(kept, ", "))
	}
}

func bindCookies(h http.Header) {
	cookies := h.Values("Set-Cookie")
	if len(cookies) == 0 {
		return
	}
	h.Del("Set-Cookie")
	for _, c := range cookies {
		parts := strings.Split(c, ";")
		name, value, ok := strings.Cut(parts[0], "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.EqualFold(hostPrefix+name, "__Host-whisk_session") || strings.EqualFold(name, "__Host-whisk_session") {
			continue
		}
		kept := []string{hostPrefix + name + "=" + value}
		secure, priority := false, false
		for _, p := range parts[1:] {
			an, _, _ := strings.Cut(p, "=")
			switch strings.ToLower(strings.TrimSpace(an)) {
			case "domain", "path":
				continue
			case "secure":
				secure = true
			case "priority":
				priority = true
			}
			kept = append(kept, p)
		}
		out := strings.Join(kept, ";") + "; Path=/"
		if !secure {
			out += "; Secure"
		}
		if !priority {
			out += "; Priority=High"
		}
		h.Add("Set-Cookie", out)
	}
}

func quarantineCookies(h http.Header) []string {
	values := h.Values("Cookie")
	if len(values) == 0 {
		return nil
	}
	var kept, clear []string
	seen := map[string]bool{}
	for _, v := range values {
		for _, pair := range strings.Split(v, ";") {
			pair = strings.TrimSpace(pair)
			name, value, _ := strings.Cut(pair, "=")
			name = strings.TrimSpace(name)
			switch {
			case pair == "":
			case name == sessionCookie:
				kept = append(kept, pair)
			case strings.HasPrefix(name, hostPrefix):
				if len(name) > len(hostPrefix) {
					kept = append(kept, name[len(hostPrefix):]+"="+value)
				}
			case cookieToken(name) && !seen[name]:
				seen[name] = true
				clear = append(clear, name+"=; Max-Age=0; Path=/; Secure")
			}
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
	return clear
}

func foreignRead(method, site, mode string) bool {
	if mutating(method) {
		return false
	}
	return (site == "same-site" || site == "cross-site") && mode != "" && mode != "navigate"
}

func appCookies(r *http.Request) bool {
	for _, c := range r.Cookies() {
		if c.Name != sessionCookie {
			return true
		}
	}
	return false
}

func cookieToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c <= ' ' || c >= 0x7f || strings.IndexByte("()<>@,;:\\\"/[]?={}", c) >= 0 {
			return false
		}
	}
	return true
}

func securityHeaders(h http.Header, preview bool) {
	h.Set("Strict-Transport-Security", "max-age=31536000")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Origin-Agent-Cluster", "?1")
	h.Set("Server", "whisk")
	if preview {
		h.Set("X-Robots-Tag", "noindex, nofollow")
	}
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
	return r.Header.Get("Sec-Fetch-Mode") == "navigate" || (r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html"))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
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
	return r != nil && isNavigation(r) && !strings.Contains(r.Header.Get("Accept"), "application/json")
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
