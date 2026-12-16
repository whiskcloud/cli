//purity:shell

package stub

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/medialink"
)

func (e *edge) media(w http.ResponseWriter, r *http.Request) {
	s := e.stub
	path := r.URL.Path
	q := r.URL.Query()
	now := time.Now()
	present := medialink.Present(q)
	expires, refused := s.judgeLink(path, q, now)
	gate := mediaGate(present, refused, e.signedIn(r), isNavigation(r))
	switch gate {
	case gateRefuseLink:
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, r, http.StatusForbidden, *refused)
		s.logf("%s %s -> 403 %s", r.Method, path, refused.Error.Code)
		return
	case gateLogin:
		w.Header().Set("Cache-Control", "private, no-store")
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, loginRedirect(r.URL.RequestURI()), http.StatusFound)
		return
	case gateUnsigned:
		w.Header().Set("Cache-Control", "private, no-store")
		writeError(w, r, http.StatusUnauthorized, mediaUnsignedBody())
		return
	}
	kept := mediaNotKept(path)
	if kept != nil {
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, r, http.StatusNotFound, *kept)
		return
	}
	wide, high, err := stubImageSize(q)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, r, http.StatusBadRequest, imageSizeBody(err))
		return
	}
	w.Header().Set("Cache-Control", mediaCacheControl(present, expires, now))
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(greyPNG(wide, high))
}

func (a *api) links(w http.ResponseWriter, r *http.Request) {
	s := a.stub
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("Signing links needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	var in struct {
		Paths     []string `json:"paths"`
		ExpiresIn int64    `json:"expires_in"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(&in); err != nil {
		writeError(w, r, 400, linksBodyInvalid())
		return
	}
	ttl, problem := linksProblem(in.ExpiresIn, in.Paths)
	if problem != nil {
		writeError(w, r, 400, *problem)
		return
	}
	exp := medialink.Expiry(time.Now(), ttl)
	links, refused := signAll(in.Paths, s.mediaKey, s.appID, exp, s.edgeURL)
	if refused != nil {
		writeError(w, r, 400, *refused)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, apitypes.MediaLinks{ExpiresAt: exp, Links: links})
}

func signAll(paths []string, key []byte, appID string, exp time.Time, edgeURL string) ([]apitypes.MediaLink, *werrors.Body) {
	links := []apitypes.MediaLink{}
	for i, raw := range paths {
		kind, id, q, err := medialink.Address(raw)
		plan, problem := planLink(i, raw, kind, id, q, err)
		if problem != nil {
			return nil, problem
		}
		signed := medialink.SignedPath(plan.Raw, exp.Unix(), stubKeyGeneration, medialink.Sign(key, appID, plan.Resource, exp.Unix(), stubKeyGeneration))
		links = append(links, apitypes.MediaLink{ID: plan.ID, Path: signed, URL: edgeURL + signed})
	}
	return links, nil
}
