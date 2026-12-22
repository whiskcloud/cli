package medialink

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/whisk-run/contract/sigv4"
)

const (
	ParamExpires   = "exp"
	ParamKey       = "kid"
	ParamSignature = "sig"
)

const (
	DefaultLifetime = time.Hour
	MinLifetime     = time.Minute
	MaxLifetime     = 12 * time.Hour
	MaxLinks        = 100
)

const version = "whisk-media-link-v1"

var (
	ErrMalformed = errors.New("the link's exp, kid or sig is missing or malformed")
	ErrBad       = errors.New("the link's signature does not match")
	ErrExpired   = errors.New("the link has expired")
)

type Claim struct {
	Expires int64
	Key     int
	Sig     []byte
}

func Present(q url.Values) bool {
	_, ok := q[ParamSignature]
	return ok
}

func Parse(q url.Values) (Claim, error) {
	if len(q[ParamExpires]) != 1 || len(q[ParamKey]) != 1 || len(q[ParamSignature]) != 1 {
		return Claim{}, ErrMalformed
	}
	exp, err := strconv.ParseInt(q.Get(ParamExpires), 10, 64)
	if err != nil || exp <= 0 {
		return Claim{}, ErrMalformed
	}
	kid, err := strconv.Atoi(q.Get(ParamKey))
	if err != nil || kid < 1 {
		return Claim{}, ErrMalformed
	}
	raw := q.Get(ParamSignature)
	sig, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil || len(sig) != sha256.Size || len(raw) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return Claim{}, ErrMalformed
	}
	return Claim{Expires: exp, Key: kid, Sig: sig}, nil
}

func Message(appID, resource string, exp int64, kid int) []byte {
	return []byte(strings.Join([]string{version, appID, resource, strconv.FormatInt(exp, 10), strconv.Itoa(kid)}, "\n"))
}

func Sign(key []byte, appID, resource string, exp int64, kid int) string {
	return base64.RawURLEncoding.EncodeToString(mac(key, appID, resource, exp, kid))
}

func Query(exp int64, kid int, sig string) string {
	return ParamExpires + "=" + strconv.FormatInt(exp, 10) + "&" + ParamKey + "=" + strconv.Itoa(kid) + "&" + ParamSignature + "=" + sig
}

func Carry(q url.Values) string {
	return Query(parseInt64(q.Get(ParamExpires)), parseInt(q.Get(ParamKey)), q.Get(ParamSignature))
}

func Verify(key []byte, appID, resource string, c Claim, now time.Time) error {
	if !hmac.Equal(c.Sig, mac(key, appID, resource, c.Expires, c.Key)) {
		return ErrBad
	}
	if now.Unix() >= c.Expires {
		return ErrExpired
	}
	return nil
}

func mac(key []byte, appID, resource string, exp int64, kid int) []byte {
	return sigv4.HMAC(key, string(Message(appID, resource, exp, kid)))
}

func ImageResource(id string, q url.Values) string {
	fit := cmp.Or(strings.ToLower(strings.TrimSpace(q.Get("fit"))), "contain")
	format := imageFormat(strings.ToLower(strings.TrimSpace(q.Get("format"))))
	return "img/" + id + "?w=" + imageSide(q.Get("w")) + "&h=" + imageSide(q.Get("h")) + "&fit=" + url.QueryEscape(fit) + "&format=" + url.QueryEscape(format)
}

func imageSide(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "0"
	}
	if n, err := strconv.Atoi(v); err == nil {
		return strconv.Itoa(n)
	}
	return url.QueryEscape(v)
}

func imageFormat(format string) string {
	switch format {
	case "":
		return "auto"
	case "jpg":
		return "jpeg"
	}
	return format
}

func MediaResource(id string) string { return "media/" + id }

func FileResource(id string) string { return "file/" + id }

func Resource(path string, q url.Values) (resource string, ok bool) {
	if id, found := strings.CutPrefix(path, "/.whisk/file/"); found && id != "" && !strings.Contains(id, "/") {
		return FileResource(id), true
	}
	if id, found := strings.CutPrefix(path, "/.whisk/img/"); found && id != "" && !strings.Contains(id, "/") {
		return ImageResource(id, q), true
	}
	if rest, found := strings.CutPrefix(path, "/.whisk/media/"); found {
		id, _, _ := strings.Cut(rest, "/")
		if id != "" {
			return MediaResource(id), true
		}
	}
	return "", false
}

const (
	KindImage = "img"
	KindMedia = "media"
	KindFile  = "file"
)

func SignedPath(raw string, exp int64, kid int, sig string) string {
	if strings.Contains(raw, "?") {
		return raw + "&" + Query(exp, kid, sig)
	}
	return raw + "?" + Query(exp, kid, sig)
}

type address struct {
	raw     string
	path    string
	query   string
	plain   bool
	values  url.Values
	badURL  error
	badArgs error
}

func addressed(a address) (kind, id string, q url.Values, err error) {
	switch {
	case a.badURL != nil || !a.plain || !strings.HasPrefix(a.raw, "/"):
		return "", "", nil, fmt.Errorf("%q is not a path such as /.whisk/img/<id>?w=800 or /.whisk/media/<id>", a.raw)
	case a.badArgs != nil:
		return "", "", nil, fmt.Errorf("%q has a query that does not parse", a.raw)
	case a.values.Has(ParamExpires) || a.values.Has(ParamKey) || a.values.Has(ParamSignature):
		return "", "", nil, fmt.Errorf("%q already carries exp, kid or sig; send the address without them", a.raw)
	}
	upload, name, bare := uploadOf(a.path)
	switch {
	case upload == "":
		return "", "", nil, fmt.Errorf("%q is not an upload's address; sign /.whisk/img/<id>?w=…, /.whisk/media/<id> or /.whisk/file/<id>", a.raw)
	case bare != "" && a.query != "":
		return "", "", nil, fmt.Errorf("%q has a query; %s", a.raw, bare)
	}
	return upload, name, a.values, nil
}

func uploadOf(path string) (kind, id, bare string) {
	if rest, ok := strings.CutPrefix(path, "/.whisk/img/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return KindImage, rest, ""
	}
	if rest, ok := strings.CutPrefix(path, "/.whisk/file/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return KindFile, rest, "a file takes none"
	}
	rest, ok := strings.CutPrefix(path, "/.whisk/media/")
	media, file, nested := strings.Cut(rest, "/")
	if ok && media != "" && (!nested || (file != "" && !strings.Contains(file, "/"))) {
		return KindMedia, media, "video and audio take none"
	}
	return "", "", ""
}

func Expiry(now time.Time, ttl time.Duration) time.Time {
	step := max(ttl/4, 15*time.Second).Truncate(time.Second)
	end := now.Add(ttl).Unix()
	s := int64(step / time.Second)
	return time.Unix(end-end%s, 0).UTC()
}

func Lifetime(seconds int64) (time.Duration, bool) {
	if seconds == 0 {
		return DefaultLifetime, true
	}
	d := time.Duration(seconds) * time.Second
	if seconds < 0 || seconds > int64(MaxLifetime/time.Second) || d < MinLifetime {
		return 0, false
	}
	return d, true
}

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func parseInt(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func plainPath(u *url.URL) bool {
	return u.Scheme == "" && u.Host == "" && u.User == nil && u.Fragment == ""
}
