//purity:shell

package stub

import (
	"net/http"
	"time"

	"github.com/whisk-run/contract/routes"
)

func (e *edge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	s := e.stub
	reqID := newULID()
	stripWhiskHeaders(r.Header)
	for _, c := range quarantineCookies(r.Header) {
		w.Header().Add("Set-Cookie", c)
	}
	r.Header.Set("X-Whisk-Request-Id", reqID)
	w.Header().Set("X-Whisk-Request-Id", reqID)
	securityHeaders(w.Header(), false)
	r.Body = http.MaxBytesReader(w, r.Body, s.bodyLimit)

	path := r.URL.Path
	ambiguous := routes.Ambiguous(r.URL.EscapedPath())
	if ambiguous {
		writeError(w, r, http.StatusBadRequest, pathAmbiguousBody())
		return
	}
	pushed := e.servePush(w, r)
	if pushed {
		return
	}
	route := edgeRoute(path, s.manifest.IsService(path))
	switch route {
	case routeLogin:
		e.login(w, r)
		return
	case routeLogout:
		e.logout(w, r)
		return
	case routeReady:
		w.WriteHeader(http.StatusOK)
		return
	case routeMedia:
		e.media(w, r)
		return
	case routeService:
		writeError(w, r, http.StatusUnauthorized, serviceRouteBody(path))
		return
	}

	exempt := s.manifest.CSRFExempt(path)
	dropped := dropForeignCookie(foreignRead(r.Method, r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Sec-Fetch-Mode")), exempt)
	if dropped {
		r.Header.Del("Cookie")
	}
	for _, kv := range flagHeaders(s.flags) {
		r.Header.Set(kv[0], kv[1])
	}
	public := s.manifest.IsPublic(path)
	verdict := edgeAccess(accessIn{SignedIn: e.signedIn(r), Public: public, Navigation: isNavigation(r), Mutating: mutating(r.Method),
		AppCookies: appCookies(r), CSRFExempt: exempt, HasAuthorization: r.Header.Get("Authorization") != "", SameOrigin: sameOrigin(r),
		Identity: identityOf(s.identity), Org: s.orgID, Session: s.sessionID})
	switch verdict.Action {
	case actionLogin:
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, loginRedirect(r.URL.RequestURI()), http.StatusFound)
		return
	case actionDeny:
		w.Header().Set("WWW-Authenticate", wwwAuthenticate(r.Host))
		writeError(w, r, http.StatusUnauthorized, signInRequiredBody(path))
		return
	case actionCSRF:
		writeError(w, r, http.StatusForbidden, csrfBody(r.Method, path, r.Header.Get("Sec-Fetch-Site")))
		return
	}
	for _, kv := range verdict.Headers {
		r.Header.Set(kv[0], kv[1])
	}

	needsChallenge := wantsChallenge(r.Method, s.manifest.NeedsChallenge(path))
	if needsChallenge {
		passed := e.challengePassed(r)
		if !passed {
			writeError(w, r, http.StatusForbidden, challengeBody(path, s.altcha.newChallenge(time.Now())))
			return
		}
	}

	for _, kv := range cacheHeaders(public) {
		w.Header().Set(kv[0], kv[1])
	}
	rec := &statusRecorder{ResponseWriter: w, status: 200}
	e.proxy.ServeHTTP(rec, r)
	s.logf("%s %s -> %d (%s) %s", r.Method, path, rec.status, verdict.Audience, time.Since(start).Round(time.Millisecond))
}
