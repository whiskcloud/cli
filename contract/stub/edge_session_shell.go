//purity:shell

package stub

import (
	"encoding/json"
	"io"
	"net/http"

	werrors "github.com/whisk-run/contract/errors"
)

func (e *edge) login(w http.ResponseWriter, r *http.Request) {
	ret := safeReturn(r.URL.Query().Get("return"))
	if e.stub.identity == nil {
		writeError(w, r, http.StatusBadRequest, noIdentityBody())
		return
	}
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, sessionCookieFor(e.stub.sessionValue, 12*3600))
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, ret, http.StatusSeeOther)
}

func (e *edge) logout(w http.ResponseWriter, r *http.Request) {
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, sessionCookieFor("", -1))
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, safeReturn(r.URL.Query().Get("return")), http.StatusSeeOther)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, body werrors.Body) {
	page := pageWanted(r)
	w.Header().Set("Content-Type", errorContentType(page))
	w.WriteHeader(status)
	if page {
		_, _ = io.WriteString(w, errorPage(body))
		return
	}
	enc := json.NewEncoder(w)
	_ = enc.Encode(body)
}
