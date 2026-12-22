//purity:shell

package connect

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"hash"
	"slices"
	"strings"
	"time"
)

func NewEnv(secrets map[string]string, req *Request, token string, now time.Time) Env {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return envOf(secrets, req, token, now, b)
}

func (c call) eval(env Env) (value, error) {
	args, err := evaluate(c.args, env)
	if err != nil {
		return value{}, err
	}
	if err := expiryOf(c.fn, args, env.Now); err != nil {
		return value{}, err
	}
	v, runErr := invoke(c.fn, args)
	return named(c.fn, v, runErr)
}

func invoke(fn string, a []value) (value, error) {
	switch fn {
	case "hmac_sha1", "hmac_sha256", "hmac_sha512":
		return value{b: macOf(macHash(fn).New, a[0].bytes(), a[1].bytes())}, nil
	case "jwt":
		return runJWT(a)
	case "sign":
		return runSign(a)
	}
	return computed(fn, a)
}

func macOf(h func() hash.Hash, key, msg []byte) []byte {
	m := hmac.New(h, key)
	m.Write(msg)
	return m.Sum(nil)
}

func runJWT(a []value) (value, error) {
	alg, input, err := unsignedJWT(a)
	if err != nil {
		return value{}, err
	}
	sig, sigErr := jwtSignature(alg, a[1].bytes(), []byte(input))
	if sigErr != nil {
		return value{}, sigErr
	}
	return str(input + "." + base64.RawURLEncoding.EncodeToString(sig)), nil
}

func jwtSignature(alg string, key, input []byte) ([]byte, error) {
	switch alg {
	case "HS256":
		return macOf(sha256.New, key, input), nil
	case "HS384":
		return macOf(sha512.New384, key, input), nil
	case "HS512":
		return macOf(sha512.New, key, input), nil
	}
	return signWith(alg, key, input)
}

func runSign(a []value) (value, error) {
	sig, err := signWith(a[0].text(), a[1].bytes(), a[2].bytes())
	return value{b: sig}, err
}

func digest(h crypto.Hash, msg []byte) []byte {
	x := h.New()
	x.Write(msg)
	return x.Sum(nil)
}

func signWith(alg string, keyPEM, msg []byte) ([]byte, error) {
	key, err := privateKey(keyPEM)
	if err != nil {
		return nil, err
	}
	switch alg {
	case "RS256", "RS384", "RS512", "PS256":
		return signRSA(alg, key, msg)
	case "ES256":
		return signEC(key, msg)
	case "EdDSA":
		return signEd(key, msg)
	}
	return nil, errors.New("unknown algorithm " + alg)
}

func signRSA(alg string, key any, msg []byte) ([]byte, error) {
	k, err := rsaKey(alg, key)
	if err != nil {
		return nil, err
	}
	h := rsaHash(alg)
	if pss := pssOptions(alg); pss != nil {
		return rsa.SignPSS(rand.Reader, k, h, digest(h, msg), pss)
	}
	return rsa.SignPKCS1v15(rand.Reader, k, h, digest(h, msg))
}

func signEC(key any, msg []byte) ([]byte, error) {
	k, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("ES256 needs an EC P-256 private key")
	}
	r, s, err := ecdsa.Sign(rand.Reader, k, digest(crypto.SHA256, msg))
	if err != nil {
		return nil, err
	}
	return slices.Concat(pad32(r), pad32(s)), nil
}

func signEd(key any, msg []byte) ([]byte, error) {
	k, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("EdDSA needs an Ed25519 private key")
	}
	return ed25519.Sign(k, msg), nil
}

func privateKey(text []byte) (any, error) {
	block, _ := pem.Decode([]byte(strings.ReplaceAll(string(text), `\n`, "\n")))
	if block == nil {
		return nil, errors.New("the key is not PEM")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	return nil, errors.New("the key is not a PKCS#8, PKCS#1 or EC private key")
}
