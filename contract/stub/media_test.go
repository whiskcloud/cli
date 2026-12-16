package stub

import (
	"bytes"
	"errors"
	"image/png"
	"net/url"
	"strings"
	"testing"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/medialink"
)

func TestStubImageSize(t *testing.T) {
	for _, tc := range []struct {
		query string
		w, h  int
		bad   string
	}{
		{"", 640, 480, ""},
		{"w=200", 200, 150, ""},
		{"h=90", 120, 90, ""},
		{"w=200&h=50", 200, 50, ""},
		{"w=1", 1, 1, ""},
		{"w=4096", 4096, 3072, ""},
		{"w=0", 0, 0, "w=0 is not a whole number"},
		{"w=4097", 0, 0, "w=4097"},
		{"h=-1", 0, 0, "h=-1"},
		{"w=abc", 0, 0, "w=abc"},
		{"w=200&h=0", 0, 0, "h=0"},
	} {
		q, _ := url.ParseQuery(tc.query)
		w, h, err := stubImageSize(q)
		if tc.bad != "" {
			if err == nil || !strings.Contains(err.Error(), tc.bad) {
				t.Errorf("%q: err = %v, want one naming %q", tc.query, err, tc.bad)
			}
			continue
		}
		if err != nil || w != tc.w || h != tc.h {
			t.Errorf("%q: %d x %d, %v; want %d x %d", tc.query, w, h, err, tc.w, tc.h)
		}
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(greyPNG(200, 150)))
	if err != nil || cfg.Width != 200 || cfg.Height != 150 {
		t.Errorf("greyPNG = %+v, %v", cfg, err)
	}
}

func TestMediaGate(t *testing.T) {
	refused := &werrors.Body{}
	for _, tc := range []struct {
		name                 string
		present              bool
		refused              *werrors.Body
		signedIn, navigation bool
		want                 string
	}{
		{"a good link, signed out", true, nil, false, false, gateServe},
		{"a bad link, even signed in", true, refused, true, false, gateRefuseLink},
		{"no link, signed in", false, nil, true, false, gateServe},
		{"no link, signed out, a page", false, nil, false, true, gateLogin},
		{"no link, signed out, a fetch", false, nil, false, false, gateUnsigned},
		{"a good link, a page, signed out", true, nil, false, true, gateServe},
	} {
		if got := mediaGate(tc.present, tc.refused, tc.signedIn, tc.navigation); got != tc.want {
			t.Errorf("%s: mediaGate = %q, want %q", tc.name, got, tc.want)
		}
	}
	if b := mediaUnsignedBody(); b.Error.Code != "AUTH_REQUIRED" || b.Error.Fix == "" {
		t.Errorf("unsigned body = %+v", b.Error)
	}
	for path, want := range map[string]string{"/.whisk/media/01V": "no video or audio", "/.whisk/file/01D": "no file to give", "/.whisk/img/01I": ""} {
		got := mediaNotKept(path)
		if (want == "") != (got == nil) || (got != nil && (!strings.Contains(got.Error.Message, want) || got.Error.Fix == "")) {
			t.Errorf("mediaNotKept(%q) = %+v, want one saying %q", path, got, want)
		}
	}
	if b := imageSizeBody(errors.New("w=0 is wrong")); b.Error.Code != "INVALID_REQUEST" || b.Error.Fix == "" {
		t.Errorf("image size body = %+v", b.Error)
	}
	if !mediaPath("/.whisk/img/x") || !mediaPath("/.whisk/media/x") || !mediaPath("/.whisk/file/x") || mediaPath("/notes") || mediaPath("/.whisk/login") {
		t.Error("mediaPath")
	}
}

func TestMediaCacheControl(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		signed  bool
		expires time.Time
		want    string
	}{
		{"signed in", false, time.Time{}, "private, max-age=300"},
		{"a link with a day left", true, now.Add(24 * time.Hour), "private, max-age=300"},
		{"a link with a minute left", true, now.Add(time.Minute), "private, max-age=60"},
		{"a link that just ended", true, now.Add(-time.Second), "private, max-age=0"},
	} {
		if got := mediaCacheControl(tc.signed, tc.expires, now); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestJudgeLink(t *testing.T) {
	s := &stub{mediaKey: []byte("0123456789abcdef0123456789abcdef"), appID: "01APP"}
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	path := "/.whisk/img/01UP"
	sign := func(exp time.Time, kid int, query string) url.Values {
		q, _ := url.ParseQuery(query)
		res, _ := medialink.Resource(path, q)
		sig := medialink.Sign(s.mediaKey, s.appID, res, exp.Unix(), kid)
		q.Set("exp", itoa(exp.Unix()))
		q.Set("kid", itoa(int64(kid)))
		q.Set("sig", sig)
		return q
	}
	future := now.Add(10 * time.Minute)
	good := sign(future, 1, "w=200")
	if exp, refused := s.judgeLink(path, good, now); refused != nil || !exp.Equal(future) {
		t.Fatalf("a good link: %v, %v", exp, refused)
	}
	changed := sign(future, 1, "w=200")
	changed.Set("w", "400")
	other := sign(future, 1, "w=200")
	for name, tc := range map[string]struct {
		path string
		q    url.Values
		code string
	}{
		"a larger size":      {path, changed, "MEDIA_LINK_INVALID"},
		"another upload":     {"/.whisk/img/01UQ", good, "MEDIA_LINK_INVALID"},
		"another key":        {path, sign(future, 2, "w=200"), "MEDIA_LINK_INVALID"},
		"no signature":       {path, url.Values{"exp": {"1"}, "kid": {"1"}}, "MEDIA_LINK_INVALID"},
		"an unsignable path": {"/notes", other, "MEDIA_LINK_INVALID"},
		"expired":            {path, sign(now.Add(-time.Minute), 1, "w=200"), "MEDIA_LINK_EXPIRED"},
	} {
		_, refused := s.judgeLink(tc.path, tc.q, now)
		if refused == nil || refused.Error.Code != tc.code || refused.Error.Fix == "" {
			t.Errorf("%s: refused = %+v, want %s", name, refused, tc.code)
		}
	}
}

func TestLinksRules(t *testing.T) {
	for _, tc := range []struct {
		name      string
		expiresIn int64
		paths     []string
		ok        bool
	}{
		{"one image", 0, []string{"/.whisk/img/01UP"}, true},
		{"ten minutes", 600, []string{"/.whisk/img/01UP"}, true},
		{"too short", 5, []string{"/.whisk/img/01UP"}, false},
		{"too long", 43201, []string{"/.whisk/img/01UP"}, false},
		{"no paths", 0, nil, false},
		{"too many paths", 0, make([]string, medialink.MaxLinks+1), false},
	} {
		ttl, problem := linksProblem(tc.expiresIn, tc.paths)
		if (problem == nil) != tc.ok || (tc.ok && ttl <= 0) || (!tc.ok && (problem.Error.Code != "INVALID_REQUEST" || problem.Error.Fix == "")) {
			t.Errorf("%s: linksProblem = %v, %+v", tc.name, ttl, problem)
		}
	}
	if b := linksBodyInvalid(); b.Error.Code != "INVALID_REQUEST" || b.Error.Fix == "" {
		t.Errorf("body invalid = %+v", b.Error)
	}
	for _, tc := range []struct {
		name string
		raw  string
		bad  bool
		res  string
	}{
		{"an image", "/.whisk/img/01UP?w=200", false, "img/01UP?w=200"},
		{"a video", "/.whisk/media/01VID/embed", false, ""},
		{"not an upload", "/notes", true, ""},
		{"a zero width", "/.whisk/img/01UP?w=0", true, ""},
		{"already signed", "/.whisk/img/01UP?w=1&sig=x", true, ""},
	} {
		kind, id, q, err := medialink.Address(tc.raw)
		plan, problem := planLink(3, tc.raw, kind, id, q, err)
		if (problem != nil) != tc.bad {
			t.Errorf("%s: planLink = %+v, %+v", tc.name, plan, problem)
			continue
		}
		if problem != nil && (problem.Error.Code != "INVALID_REQUEST" || problem.Error.Details["index"] != 3 || problem.Error.Details["path"] != tc.raw) {
			t.Errorf("%s: problem = %+v", tc.name, problem.Error)
		}
		if problem == nil && (plan.ID != id || plan.Raw != tc.raw || plan.Resource == "") {
			t.Errorf("%s: plan = %+v", tc.name, plan)
		}
	}
}
