//purity:shell

package stub

import (
	"net/http"
	"net/http/httputil"
	"time"

	werrors "github.com/whisk-run/contract/errors"
)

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
	payload := challengePayload(r)
	return payload != "" && e.stub.altcha.verify(payload, time.Now())
}

func challengePayload(r *http.Request) string {
	header := r.Header.Get("X-Altcha")
	posted := postsForm(header, r.Header.Get("Content-Type"))
	if !posted {
		return header
	}
	if err := r.ParseForm(); err != nil {
		return header
	}
	return r.PostForm.Get("altcha")
}

func stripWhiskHeaders(h http.Header) {
	for _, name := range whiskHeaderNames(h) {
		h.Del(name)
	}
}

func keepSiteDataLocal(h http.Header) {
	values := h.Values("Clear-Site-Data")
	if len(values) == 0 {
		return
	}
	h.Del("Clear-Site-Data")
	kept := siteDataKept(values)
	if kept != "" {
		h.Set("Clear-Site-Data", kept)
	}
}

func bindCookies(h http.Header) {
	cookies := h.Values("Set-Cookie")
	if len(cookies) == 0 {
		return
	}
	h.Del("Set-Cookie")
	for _, c := range boundCookies(cookies) {
		h.Add("Set-Cookie", c)
	}
}

func quarantineCookies(h http.Header) []string {
	values := h.Values("Cookie")
	if len(values) == 0 {
		return nil
	}
	kept, clear := quarantined(values)
	h.Del("Cookie")
	if kept != "" {
		h.Set("Cookie", kept)
	}
	return clear
}

func appCookies(r *http.Request) bool {
	return hasAppCookie(r.Cookies())
}

func securityHeaders(h http.Header, preview bool) {
	for _, kv := range securityHeaderPairs(preview) {
		h.Set(kv[0], kv[1])
	}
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
