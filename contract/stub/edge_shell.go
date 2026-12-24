//purity:shell

package stub

import (
	"encoding/json"
	"net/http"
	"time"
)

func (e *edge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	s := e.stub
	e.stamp(w, r)
	path := r.URL.Path
	switch route := entryRoute(r.URL.EscapedPath(), path, s.manifest.IsService(path)); route {
	case routeApp:
		e.serveApp(w, r, start)
	case routeAmbiguous, routeService:
		status, body := routeRefusal(route, path)
		writeError(w, r, status, body)
	default:
		e.serveOwn(w, r, route)
	}
}

func (e *edge) stamp(w http.ResponseWriter, r *http.Request) {
	reqID := newULID()
	stripWhiskHeaders(r.Header)
	for _, c := range quarantineCookies(r.Header) {
		w.Header().Add("Set-Cookie", c)
	}
	r.Header.Set("X-Whisk-Request-Id", reqID)
	w.Header().Set("X-Whisk-Request-Id", reqID)
	securityHeaders(w.Header(), false)
	r.Body = http.MaxBytesReader(w, r.Body, e.stub.bodyLimit)
}

func (e *edge) serveOwn(w http.ResponseWriter, r *http.Request, route string) {
	switch route {
	case routeLogin, routeLogout:
		e.signing(w, r, route)
	case routeMedia:
		e.media(w, r)
	case routePush:
		e.servePush(w, r)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func (e *edge) signing(w http.ResponseWriter, r *http.Request, route string) {
	switch route {
	case routeLogin:
		e.login(w, r)
	default:
		e.logout(w, r)
	}
}

func (e *edge) serveApp(w http.ResponseWriter, r *http.Request, start time.Time) {
	s := e.stub
	path := r.URL.Path
	exempt := s.manifest.CSRFExempt(path)
	e.screen(r, exempt)
	public := s.manifest.IsPublic(path)
	verdict := e.accessVerdict(r, public, exempt)
	refused := accessRefusal(verdict.Action, r.Method, path, r.Host, r.URL.RequestURI(), r.Header.Get("Sec-Fetch-Site"))
	if refused != nil {
		refuse(w, r, *refused)
		return
	}
	for _, kv := range verdict.Headers {
		r.Header.Set(kv[0], kv[1])
	}
	unsolved := e.unsolved(r)
	if unsolved {
		writeError(w, r, http.StatusForbidden, challengeBody(path, s.altcha.newChallenge(time.Now())))
		return
	}
	for _, kv := range cacheHeaders(public) {
		w.Header().Set(kv[0], kv[1])
	}
	rec := &statusRecorder{ResponseWriter: w, status: 200}
	e.proxy.ServeHTTP(rec, r)
	s.logf("%s %s -> %d (%s) %s", r.Method, path, rec.status, verdict.Audience, time.Since(start).Round(time.Millisecond))
}

func (e *edge) screen(r *http.Request, exempt bool) {
	dropped := dropForeignCookie(foreignRead(r.Method, r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Sec-Fetch-Mode")), exempt)
	if dropped {
		r.Header.Del("Cookie")
	}
	for _, kv := range flagHeaders(e.stub.flags) {
		r.Header.Set(kv[0], kv[1])
	}
}

func (e *edge) accessVerdict(r *http.Request, public, exempt bool) accessOut {
	s := e.stub
	return edgeAccess(accessIn{SignedIn: e.signedIn(r), Public: public, Navigation: isNavigation(r), Mutating: mutating(r.Method),
		AppCookies: appCookies(r), CSRFExempt: exempt, HasAuthorization: r.Header.Get("Authorization") != "", SameOrigin: sameOrigin(r),
		Identity: identityOf(s.identity), Org: s.orgID, Session: s.sessionID})
}

func (e *edge) unsolved(r *http.Request) bool {
	return wantsChallenge(r.Method, e.stub.manifest.NeedsChallenge(r.URL.Path)) && !e.challengePassed(r)
}

func refuse(w http.ResponseWriter, r *http.Request, to refusal) {
	redirected := to.location != ""
	if redirected {
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, to.location, http.StatusFound)
		return
	}
	for _, kv := range signInHeaders(to) {
		w.Header().Set(kv[0], kv[1])
	}
	writeError(w, r, to.status, to.body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	_ = enc.Encode(v)
}
