//purity:shell

package tokensig

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"time"
)

func Sign(key ed25519.PrivateKey, method, requestURI string, now time.Time, body []byte, token string) string {
	t := now.Unix()
	return signedAt(t, ed25519.Sign(key, Canonical(method, requestURI, t, body, token)))
}

func Verify(pub ed25519.PublicKey, header, method, requestURI string, body []byte, token string, now time.Time) error {
	return VerifySum(pub, header, method, requestURI, BodySum(body), token, now)
}

func VerifySum(pub ed25519.PublicKey, header, method, requestURI, bodySum, token string, now time.Time) error {
	t, sig, err := Parse(header)
	if err != nil {
		return err
	}
	if err := fresh(pub, now.Sub(time.Unix(t, 0))); err != nil {
		return err
	}
	return verdict(ed25519.Verify(pub, CanonicalSum(method, requestURI, t, bodySum, token), sig))
}

func NewKey() (publicKey, privateKey string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return EncodePublic(pub), base64.StdEncoding.EncodeToString(priv.Seed()), nil
}

func ParsePrivate(s string) (ed25519.PrivateKey, error) {
	b, err := seed(s)
	if err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(b), nil
}
