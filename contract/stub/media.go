package stub

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"strconv"
	"strings"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/medialink"
)

const stubKeyGeneration = 1

func mediaPath(path string) bool {
	return strings.HasPrefix(path, "/.whisk/img/") || strings.HasPrefix(path, "/.whisk/media/") || strings.HasPrefix(path, "/.whisk/file/")
}

func (s *stub) judgeLink(path string, q url.Values, now time.Time) (time.Time, *werrors.Body) {
	invalid := func(msg string) *werrors.Body {
		b := werrors.New("MEDIA_LINK_INVALID", msg, "Use the link exactly as POST …/uploads/links answered it, changing nothing in its query; ask for another size with a new link.", nil)
		return &b
	}
	resource, ok := medialink.Resource(path, q)
	if !ok {
		return time.Time{}, invalid("This address cannot be signed.")
	}
	c, err := medialink.Parse(q)
	if err != nil {
		return time.Time{}, invalid("The link's exp, kid or sig is missing or malformed.")
	}
	if c.Key != stubKeyGeneration {
		return time.Time{}, invalid("The link was signed with a key this app has since replaced.")
	}
	switch err := medialink.Verify(s.mediaKey, s.appID, resource, c, now); {
	case errors.Is(err, medialink.ErrExpired):
		at := time.Unix(c.Expires, 0).UTC()
		b := werrors.New("MEDIA_LINK_EXPIRED", "This link expired at "+at.Format(time.RFC3339)+".",
			"Draw the page again: the app issues a fresh link with POST …/uploads/links each time it shows the file.", map[string]any{"expired_at": at})
		return time.Time{}, &b
	case err != nil:
		return time.Time{}, invalid("The link's signature does not match what it asks for: it was changed, or it was made for another size, file or app.")
	}
	return time.Unix(c.Expires, 0), nil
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

func greyPNG(wide, high int) []byte {
	img := image.NewGray(image.Rect(0, 0, wide, high))
	for i := range img.Pix {
		img.Pix[i] = 0xc8
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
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

func mediaCacheControl(signed bool, expires, now time.Time) string {
	maxAge := 300
	if signed {
		maxAge = min(maxAge, max(0, int(expires.Sub(now)/time.Second)))
	}
	return fmt.Sprintf("private, max-age=%d", maxAge)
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
	err := addressErr
	if err == nil && kind == medialink.KindImage {
		_, _, err = stubImageSize(q)
	}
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
