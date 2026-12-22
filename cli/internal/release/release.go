package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"
)

func AssetName(goos, goarch string) string {
	name := "whisk_" + goos + "_" + goarch
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

func ParseSums(text string) map[string]string {
	return maps.Collect(func(yield func(string, string) bool) {
		for _, line := range strings.Split(text, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && !yield(strings.TrimPrefix(fields[1], "*"), strings.ToLower(fields[0])) {
				return
			}
		}
	})
}

func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func Newer(current, served string) bool {
	trimmed := strings.TrimSpace(served)
	return trimmed != "" && trimmed != strings.TrimSpace(current)
}

type Stamp struct {
	Version  string
	Released int64
}

func StampLine(st Stamp) string {
	return fmt.Sprintf("# whisk %s released %d", st.Version, st.Released)
}

func ParseStamp(sums string) (Stamp, bool) {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) != 5 || f[0] != "#" || f[1] != "whisk" || f[3] != "released" {
			continue
		}
		t, err := strconv.ParseInt(f[4], 10, 64)
		if err != nil || t <= 0 {
			continue
		}
		return Stamp{Version: f[2], Released: t}, true
	}
	return Stamp{}, false
}

type Refusal string

const (
	RefuseUnstamped Refusal = "unstamped"
	RefuseOlder     Refusal = "older"
)

func CheckStamp(released int64, signed bool, st Stamp, stamped, force bool) Refusal {
	switch {
	case signed && !stamped:
		return RefuseUnstamped
	case stamped && released > 0 && st.Released < released && !force:
		return RefuseOlder
	}
	return ""
}

type Keypair struct {
	Private string
	Public  string
}

const badEd25519Key = "the release key is not a base64 Ed25519 private key; run make release-key"

var ErrBadSignature = errors.New("SHA256SUMS.sig does not match SHA256SUMS under the embedded release key")

const mldsaMark = "# whisk-mldsa65 "

const mldsaContextText = "whisk release SHA256SUMS"

func keypairOf(private, public []byte) Keypair {
	return Keypair{Private: base64.StdEncoding.EncodeToString(private), Public: base64.StdEncoding.EncodeToString(public)}
}

func ed25519Private(privateB64 string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privateB64))
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, errors.New(badEd25519Key)
	}
	return ed25519.PrivateKey(raw), nil
}

type verifyInput struct {
	skip bool
	pub  ed25519.PublicKey
	sig  []byte
}

func verifyInputOf(publicB64, signatureB64 string) (verifyInput, error) {
	if strings.TrimSpace(publicB64) == "" {
		return verifyInput{skip: true}, nil
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicB64))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return verifyInput{}, fmt.Errorf("the embedded release public key is not a base64 Ed25519 key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signatureB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return verifyInput{}, ErrBadSignature
	}
	return verifyInput{pub: ed25519.PublicKey(pub), sig: sig}, nil
}

func Pinned(publics []string) []string {
	return lo.Filter(publics, func(k string, _ int) bool { return strings.TrimSpace(k) != "" })
}

func AnyVerified(tried []error) (bool, error) {
	if len(tried) == 0 {
		return false, nil
	}
	if lo.Contains(tried, nil) {
		return true, nil
	}
	return false, tried[0]
}

func verdict(ok bool) (bool, error) {
	if !ok {
		return false, ErrBadSignature
	}
	return true, nil
}

func mldsaSeed(privateB64 string) ([]byte, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privateB64))
	if err != nil {
		return nil, errBadMLDSAKey
	}
	return seed, nil
}

var errBadMLDSAKey = errors.New("the release key is not a base64 ML-DSA-65 seed; run whisk-sign keygen-mldsa")

func mldsaPublicRaw(publicB64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicB64))
	if err != nil {
		return nil, errors.New("the embedded ML-DSA release public key is not base64")
	}
	return raw, nil
}

func MLDSASignatureLine(sig []byte) string { return mldsaSignatureLine(sig) }

func mldsaSignatureLine(sig []byte) string {
	return mldsaMark + base64.StdEncoding.EncodeToString(sig) + "\n"
}

type mldsaSignature struct {
	signed, sig []byte
}

func mldsaSignatures(sums []byte) []mldsaSignature {
	text := strings.TrimSuffix(string(sums), "\n")
	lines := strings.SplitAfter(text, "\n")
	return lo.FilterMap(lines, func(line string, i int) (mldsaSignature, bool) {
		encoded, ok := strings.CutPrefix(line, mldsaMark)
		if !ok || i == 0 {
			return mldsaSignature{}, false
		}
		sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		return mldsaSignature{signed: []byte(strings.Join(lines[:i], "")), sig: sig}, err == nil && onlyMarksAfter(lines[i+1:])
	})
}

func anyVerifies(sigs []mldsaSignature, verify func(signed, sig []byte) error) error {
	if slices.ContainsFunc(sigs, func(m mldsaSignature) bool { return verify(m.signed, m.sig) == nil }) {
		return nil
	}
	return ErrBadSignature
}

func onlyMarksAfter(lines []string) bool {
	return !slices.ContainsFunc(lines, func(l string) bool { return !strings.HasPrefix(l, mldsaMark) })
}
