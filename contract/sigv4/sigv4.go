package sigv4

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	Algorithm = "AWS4-HMAC-SHA256"
	Unsigned  = "UNSIGNED-PAYLOAD"
	stamp     = "20060102T150405Z"
)

func HMAC(key []byte, msg string) []byte {
	k := blockKey(key)
	inner := sha256.Sum256(slices.Concat(xor(k, 0x36), []byte(msg)))
	outer := sha256.Sum256(slices.Concat(xor(k, 0x5c), inner[:]))
	return outer[:]
}

func blockKey(key []byte) []byte {
	if len(key) > sha256.BlockSize {
		sum := sha256.Sum256(key)
		return slices.Concat(sum[:], make([]byte, sha256.BlockSize-sha256.Size))
	}
	return slices.Concat(key, make([]byte, sha256.BlockSize-len(key)))
}

func xor(k []byte, pad byte) []byte {
	out := make([]byte, len(k))
	for i, b := range k {
		out[i] = b ^ pad
	}
	return out
}

func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type Scope struct {
	Day     string
	Region  string
	Service string
}

func (s Scope) String() string {
	return s.Day + "/" + s.Region + "/" + s.Service + "/aws4_request"
}

func Stamp(now time.Time) string {
	return now.UTC().Format(stamp)
}

func ScopeAt(amz, region, service string) Scope {
	return Scope{Day: amz[:8], Region: region, Service: service}
}

func Key(secret string, s Scope) []byte {
	return HMAC(HMAC(HMAC(HMAC([]byte("AWS4"+secret), s.Day), s.Region), s.Service), "aws4_request")
}

func Escape(s string, keepSlash bool) string {
	parts := make([]string, len(s))
	for i := range len(s) {
		parts[i] = escapeByte(s[i], keepSlash)
	}
	return strings.Join(parts, "")
}

func escapeByte(c byte, keepSlash bool) string {
	if unreserved(c) || (keepSlash && c == '/') {
		return string(rune(c))
	}
	return "%" + strings.ToUpper(hex.EncodeToString([]byte{c}))
}

func unreserved(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~'
}

type Pair struct{ K, V string }

func Query(q []Pair) string {
	sorted := slices.SortedFunc(slices.Values(q), func(a, b Pair) int { return cmp.Or(strings.Compare(a.K, b.K), strings.Compare(a.V, b.V)) })
	parts := make([]string, len(sorted))
	for i, p := range sorted {
		parts[i] = Escape(p.K, false) + "=" + Escape(p.V, false)
	}
	return strings.Join(parts, "&")
}

type Request struct {
	Method  string
	Path    string
	Query   string
	Headers map[string]string
	Payload string
}

func Canonical(r Request) (canonical, signed string) {
	names := slices.Sorted(maps.Keys(r.Headers))
	lines := make([]string, len(names))
	for i, n := range names {
		lines[i] = n + ":" + strings.TrimSpace(r.Headers[n]) + "\n"
	}
	signedNames := strings.Join(names, ";")
	return strings.Join([]string{r.Method, r.Path, r.Query, strings.Join(lines, ""), signedNames, r.Payload}, "\n"), signedNames
}

func Signature(secret string, s Scope, amz, canonical string) string {
	return hex.EncodeToString(HMAC(Key(secret, s), strings.Join([]string{Algorithm, amz, s.String(), Hash([]byte(canonical))}, "\n")))
}

func Authorization(keyID, secret string, s Scope, amz string, r Request) string {
	canonical, signed := Canonical(r)
	return Algorithm + " Credential=" + keyID + "/" + s.String() + ", SignedHeaders=" + signed + ", Signature=" + Signature(secret, s, amz, canonical)
}

func Presigned(keyID, secret string, s Scope, amz string, ttl time.Duration, method, host, path string, extra []Pair) string {
	q := Query(slices.Concat([]Pair{
		{"X-Amz-Algorithm", Algorithm},
		{"X-Amz-Credential", keyID + "/" + s.String()},
		{"X-Amz-Date", amz},
		{"X-Amz-Expires", strconv.Itoa(int(ttl / time.Second))},
		{"X-Amz-SignedHeaders", "host"},
	}, extra))
	canonical, _ := Canonical(Request{Method: method, Path: path, Query: q, Headers: map[string]string{"host": host}, Payload: Unsigned})
	return q + "&X-Amz-Signature=" + Signature(secret, s, amz, canonical)
}
