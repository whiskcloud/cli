//purity:shell

package stub

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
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
	reply := planMedia(mediaAsk{method: r.Method, path: path, requestURI: r.URL.RequestURI(), query: q, present: present,
		refused: refused, expires: expires, now: now, signedIn: e.signedIn(r), navigation: isNavigation(r)})
	answerMedia(w, r, reply)
	quiet := reply.logged == ""
	if !quiet {
		s.logf("%s", reply.logged)
	}
}

func answerMedia(w http.ResponseWriter, r *http.Request, reply mediaReply) {
	w.Header().Set("Cache-Control", reply.cache)
	way := reply.way()
	switch way {
	case replyRedirects:
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, reply.location, http.StatusFound)
	case replyRefuses:
		writeError(w, r, reply.status, *reply.refusal)
	default:
		writePNG(w, reply.wide, reply.high)
	}
}

func writePNG(w http.ResponseWriter, wide, high int) {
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

type signedLink struct {
	link    apitypes.MediaLink
	problem *werrors.Body
}

func (s *stub) judgeLink(path string, q url.Values, now time.Time) (time.Time, *werrors.Body) {
	resource, claim, refused := linkClaim(path, q)
	if refused != nil {
		return time.Time{}, refused
	}
	expires := time.Unix(claim.Expires, 0)
	problem := verifyRefusal(medialink.Verify(s.mediaKey, s.appID, resource, claim, now), expires)
	if problem != nil {
		return time.Time{}, problem
	}
	return expires, nil
}

func greyPNG(wide, high int) []byte {
	img := image.NewGray(image.Rect(0, 0, wide, high))
	for i := range img.Pix {
		img.Pix[i] = 0xc8
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
