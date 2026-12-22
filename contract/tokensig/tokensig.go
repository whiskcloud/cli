package tokensig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
)

const Header = "Whisk-Signature"

const MaxSkew = 300 * time.Second

const version = "whisk-signature-v1"

var (
	ErrMissing   = errors.New("no Whisk-Signature header")
	ErrMalformed = errors.New("the Whisk-Signature header is not t=<unix seconds>, sig=<base64>")
	ErrStale     = errors.New("the signed time is more than five minutes from the server's clock")
	ErrBad       = errors.New("the signature does not match this request and the token's key")
)

func Canonical(method, requestURI string, t int64, body []byte, token string) []byte {
	return CanonicalSum(method, requestURI, t, BodySum(body), token)
}

func CanonicalSum(method, requestURI string, t int64, bodySum, token string) []byte {
	tokenSum := sha256.Sum256([]byte(token))
	return []byte(strings.Join([]string{
		version,
		strings.ToUpper(method),
		requestURI,
		strconv.FormatInt(t, 10),
		strings.ToLower(bodySum),
		hex.EncodeToString(tokenSum[:]),
	}, "\n"))
}

func BodySum(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

type parsed struct {
	t            int64
	sig          []byte
	haveT, haveS bool
	bad          bool
}

func Parse(header string) (int64, []byte, error) {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return 0, nil, ErrMissing
	}
	p := over.Fold(strings.Split(trimmed, ","), parsed{}, readPart)
	if p.bad || !p.haveT || !p.haveS {
		return 0, nil, ErrMalformed
	}
	return p.t, p.sig, nil
}

func readPart(p parsed, part string) parsed {
	k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
	switch {
	case !ok || p.bad:
		return parsed{bad: true}
	case k == "t":
		n, err := strconv.ParseInt(v, 10, 64)
		return parsed{t: n, haveT: true, sig: p.sig, haveS: p.haveS, bad: err != nil}
	case k == "sig":
		b, err := base64.StdEncoding.DecodeString(v)
		return parsed{t: p.t, haveT: p.haveT, sig: b, haveS: true, bad: err != nil || len(b) != ed25519.SignatureSize}
	}
	return p
}

func signedAt(t int64, sig []byte) string {
	return fmt.Sprintf("t=%d, sig=%s", t, base64.StdEncoding.EncodeToString(sig))
}

func fresh(pub ed25519.PublicKey, skew time.Duration) error {
	switch {
	case skew > MaxSkew || skew < -MaxSkew:
		return ErrStale
	case len(pub) != ed25519.PublicKeySize:
		return ErrBad
	}
	return nil
}

func verdict(ok bool) error {
	if ok {
		return nil
	}
	return ErrBad
}

func seed(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.SeedSize {
		return nil, errors.New("the stored private key is not a 32-byte seed in standard base64")
	}
	return b, nil
}

func EncodePublic(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

func ParsePublic(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("the public key is not 32 bytes of standard base64")
	}
	return ed25519.PublicKey(b), nil
}
