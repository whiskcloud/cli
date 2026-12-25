package stub

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/medialink"
	"github.com/whisk-run/contract/over"
)

const stubKeyGeneration = 1

func mediaPath(path string) bool {
	return strings.HasPrefix(path, "/.whisk/img/") || strings.HasPrefix(path, "/.whisk/media/") || strings.HasPrefix(path, "/.whisk/file/")
}

func stubImageSize(q url.Values) (int, int, error) {
	side := func(name string) (int, error) {
		v := strings.TrimSpace(q.Get(name))
		if v == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 4096 {
			return 0, fmt.Errorf("%s=%s is not a whole number of pixels from 1 to 4096", name, v)
		}
		return n, nil
	}
	wide, err := side("w")
	if err != nil {
		return 0, 0, err
	}
	high, err := side("h")
	if err != nil {
		return 0, 0, err
	}
	switch {
	case wide == 0 && high == 0:
		return 640, 480, nil
	case high == 0:
		return wide, max(1, wide*3/4), nil
	case wide == 0:
		return max(1, high*4/3), high, nil
	}
	return wide, high, nil
}

const (
	gateRefuseLink = "refuse-link"
	gateLogin      = "login"
	gateUnsigned   = "unsigned"
	gateServe      = "serve"
)

func mediaGate(present bool, refused *werrors.Body, signedIn, navigation bool) string {
	switch {
	case present && refused != nil:
		return gateRefuseLink
	case present:
		return gateServe
	case signedIn:
		return gateServe
	case navigation:
		return gateLogin
	}
	return gateUnsigned
}

func mediaUnsignedBody() werrors.Body {
	return werrors.New("AUTH_REQUIRED", "This upload is private to the people who use the app.",
		"Sign in at /.whisk/login, or have the app's server sign the address with POST …/uploads/links.", nil)
}

func mediaNotKept(path string) *werrors.Body {
	switch {
	case strings.HasPrefix(path, "/.whisk/media/"):
		b := werrors.New("NOT_FOUND", "The stub keeps no uploads, so there is no video or audio to play here.",
			"Play uploads on the platform; the stub only checks who may have them.", nil)
		return &b
	case strings.HasPrefix(path, "/.whisk/file/"):
		b := werrors.New("NOT_FOUND", "The stub keeps no uploads, so there is no file to give here.",
			"Open uploads on the platform; the stub only checks who may have them.", nil)
		return &b
	}
	return nil
}

func imageSizeBody(err error) werrors.Body {
	return werrors.New("INVALID_REQUEST", err.Error(), "Ask for /.whisk/img/<id>?w=800, with w and h from 1 to 4096.", nil)
}

func linkInvalid(msg string) *werrors.Body {
	b := werrors.New("MEDIA_LINK_INVALID", msg, "Use the link exactly as POST …/uploads/links answered it, changing nothing in its query; ask for another size with a new link.", nil)
	return &b
}

func linkClaim(path string, q url.Values) (string, medialink.Claim, *werrors.Body) {
	resource, ok := medialink.Resource(path, q)
	if !ok {
		return "", medialink.Claim{}, linkInvalid("This address cannot be signed.")
	}
	c, err := medialink.Parse(q)
	if err != nil {
		return "", c, linkInvalid("The link's exp, kid or sig is missing or malformed.")
	}
	if c.Key != stubKeyGeneration {
		return "", c, linkInvalid("The link was signed with a key this app has since replaced.")
	}
	return resource, c, nil
}

func verifyRefusal(err error, expires time.Time) *werrors.Body {
	switch {
	case errors.Is(err, medialink.ErrExpired):
		at := expires.UTC()
		b := werrors.New("MEDIA_LINK_EXPIRED", "This link expired at "+at.Format(time.RFC3339)+".",
			"Draw the page again: the app issues a fresh link with POST …/uploads/links each time it shows the file.", map[string]any{"expired_at": at})
		return &b
	case err != nil:
		return linkInvalid("The link's signature does not match what it asks for: it was changed, or it was made for another size, file or app.")
	}
	return nil
}

func mediaCacheControl(signed bool, expires, now time.Time) string {
	return fmt.Sprintf("private, max-age=%d", mediaMaxAge(signed, expires, now))
}

const unsignedMaxAge = 300

func mediaMaxAge(signed bool, expires, now time.Time) int {
	if !signed {
		return unsignedMaxAge
	}
	return min(unsignedMaxAge, max(0, int(expires.Sub(now)/time.Second)))
}

func linksBodyInvalid() werrors.Body {
	return werrors.New("INVALID_REQUEST", "The request body is not JSON.", `Send {"paths": ["/.whisk/img/<id>?w=800", "/.whisk/media/<id>"], "expires_in": 3600}.`, nil)
}

func linksProblem(expiresIn int64, paths []string) (time.Duration, *werrors.Body) {
	ttl, ok := medialink.Lifetime(expiresIn)
	if !ok {
		b := werrors.New("INVALID_REQUEST", fmt.Sprintf("expires_in %d is not from 60 to 43200 seconds.", expiresIn),
			"Leave expires_in out for an hour, or send the seconds the page needs the links for.", map[string]any{"expires_in": expiresIn})
		return 0, &b
	}
	if len(paths) == 0 || len(paths) > medialink.MaxLinks {
		b := werrors.New("INVALID_REQUEST", fmt.Sprintf("Ask for 1 to %d links at once; this asked for %d.", medialink.MaxLinks, len(paths)),
			"Split a longer list.", map[string]any{"paths": len(paths), "max": medialink.MaxLinks})
		return 0, &b
	}
	return ttl, nil
}

type linkPlan struct {
	ID, Raw, Resource string
}

func planLink(i int, raw string, kind string, id string, q url.Values, addressErr error) (linkPlan, *werrors.Body) {
	err := linkAddressError(kind, q, addressErr)
	if err != nil {
		b := werrors.New("INVALID_REQUEST", err.Error()+".",
			"Send each address as the page writes it: /.whisk/img/<id>?w=800 for an image, /.whisk/media/<id> for video and audio.",
			map[string]any{"path": raw, "index": i})
		return linkPlan{}, &b
	}
	path, _, _ := strings.Cut(raw, "?")
	resource, _ := medialink.Resource(path, q)
	return linkPlan{ID: id, Raw: raw, Resource: resource}, nil
}

func linkAddressError(kind string, q url.Values, addressErr error) error {
	if addressErr != nil || kind != medialink.KindImage {
		return addressErr
	}
	_, _, err := stubImageSize(q)
	return err
}

type mediaAsk struct {
	method, path, requestURI      string
	query                         url.Values
	present, signedIn, navigation bool
	refused                       *werrors.Body
	expires, now                  time.Time
}

type mediaReply struct {
	cache    string
	location string
	status   int
	refusal  *werrors.Body
	logged   string
	wide     int
	high     int
}

const (
	replyRedirects = "redirect"
	replyRefuses   = "refuse"
	replyServes    = "serve"
)

func (reply mediaReply) way() string {
	switch {
	case reply.location != "":
		return replyRedirects
	case reply.refusal != nil:
		return replyRefuses
	}
	return replyServes
}

func planMedia(ask mediaAsk) mediaReply {
	switch mediaGate(ask.present, ask.refused, ask.signedIn, ask.navigation) {
	case gateRefuseLink:
		return mediaReply{cache: "no-store", status: http.StatusForbidden, refusal: ask.refused,
			logged: fmt.Sprintf("%s %s -> 403 %s", ask.method, ask.path, ask.refused.Error.Code)}
	case gateLogin:
		return mediaReply{cache: "private, no-store", location: loginRedirect(ask.requestURI)}
	case gateUnsigned:
		unsigned := mediaUnsignedBody()
		return mediaReply{cache: "private, no-store", status: http.StatusUnauthorized, refusal: &unsigned}
	}
	return servedMedia(ask)
}

func servedMedia(ask mediaAsk) mediaReply {
	kept := mediaNotKept(ask.path)
	if kept != nil {
		return mediaReply{cache: "no-store", status: http.StatusNotFound, refusal: kept}
	}
	wide, high, err := stubImageSize(ask.query)
	if err != nil {
		body := imageSizeBody(err)
		return mediaReply{cache: "no-store", status: http.StatusBadRequest, refusal: &body}
	}
	return mediaReply{cache: mediaCacheControl(ask.present, ask.expires, ask.now), wide: wide, high: high}
}

func signAll(paths []string, key []byte, appID string, exp time.Time, edgeURL string) ([]apitypes.MediaLink, *werrors.Body) {
	signed := over.MapAt(paths, func(i int, raw string) signedLink { return signOne(i, raw, key, appID, exp, edgeURL) })
	for _, l := range signed {
		if l.problem != nil {
			return nil, l.problem
		}
	}
	return over.Map(signed, func(l signedLink) apitypes.MediaLink { return l.link }), nil
}

func signOne(i int, raw string, key []byte, appID string, exp time.Time, edgeURL string) signedLink {
	kind, id, q, err := medialink.Address(raw)
	plan, problem := planLink(i, raw, kind, id, q, err)
	if problem != nil {
		return signedLink{problem: problem}
	}
	signed := medialink.SignedPath(plan.Raw, exp.Unix(), stubKeyGeneration, medialink.Sign(key, appID, plan.Resource, exp.Unix(), stubKeyGeneration))
	return signedLink{link: apitypes.MediaLink{ID: plan.ID, Path: signed, URL: edgeURL + signed}}
}
