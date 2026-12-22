package webhook

import (
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
)

const (
	PresetHMAC  = "hmac"
	PresetToken = "token"
)

type Preset struct {
	Header           string        `yaml:"header" json:"header"`
	Algorithm        string        `yaml:"algorithm" json:"algorithm"`
	Encoding         string        `yaml:"encoding" json:"encoding"`
	Payload          string        `yaml:"payload" json:"payload"`
	Timestamp        *HeaderSource `yaml:"timestamp,omitempty" json:"timestamp,omitempty"`
	TimestampFormat  string        `yaml:"timestamp_format,omitempty" json:"timestamp_format,omitempty"`
	ID               *HeaderSource `yaml:"id,omitempty" json:"id,omitempty"`
	SignaturePattern string        `yaml:"signature_pattern,omitempty" json:"signature_pattern,omitempty"`
	SignaturePrefix  string        `yaml:"signature_prefix,omitempty" json:"signature_prefix,omitempty"`
	ToleranceSeconds int           `yaml:"tolerance_seconds,omitempty" json:"tolerance_seconds,omitempty"`
}

type HeaderSource struct {
	From    string `yaml:"from" json:"from"`
	Name    string `yaml:"name,omitempty" json:"name,omitempty"`
	Pattern string `yaml:"pattern,omitempty" json:"pattern,omitempty"`
}

func (p Preset) Check() error {
	if p.Header == "" || p.Algorithm == "" || p.Encoding == "" || p.Payload == "" {
		return errors.New("header, algorithm, encoding and payload are required")
	}
	if _, err := hasher(p.Algorithm); err != nil {
		return err
	}
	if p.Encoding != "hex" && p.Encoding != "base64" {
		return fmt.Errorf("encoding %q is not hex or base64", p.Encoding)
	}
	if strings.Contains(p.Payload, "{timestamp}") && p.Timestamp == nil {
		return errors.New("payload uses {timestamp} but no timestamp source is given")
	}
	if strings.Contains(p.Payload, "{id}") && p.ID == nil {
		return errors.New("payload uses {id} but no id source is given")
	}
	if p.ToleranceSeconds > 0 && p.Timestamp == nil {
		return errors.New("tolerance_seconds needs a timestamp source")
	}
	for _, re := range []string{p.SignaturePattern, sourcePattern(p.Timestamp), sourcePattern(p.ID)} {
		if err := checkPattern(re); err != nil {
			return err
		}
	}
	switch p.TimestampFormat {
	case "", "unix", "unix_ms", "rfc3339":
	default:
		return fmt.Errorf("timestamp_format %q is not unix, unix_ms or rfc3339", p.TimestampFormat)
	}
	for _, ph := range placeholders(p.Payload) {
		switch ph {
		case "body", "timestamp", "id", "method", "url", "form_sorted":
		default:
			return fmt.Errorf("payload placeholder {%s} is not known", ph)
		}
	}
	return nil
}

func checkPattern(re string) error {
	if re == "" {
		return nil
	}
	if _, err := regexp.Compile(re); err != nil {
		return fmt.Errorf("pattern %q does not compile: %v", re, err)
	}
	return nil
}

func sourcePattern(s *HeaderSource) string {
	if s == nil {
		return ""
	}
	return s.Pattern
}

var rePlaceholder = regexp.MustCompile(`\{([a-z_]+)\}`)

func placeholders(tpl string) []string {
	return over.Map(rePlaceholder.FindAllStringSubmatch(tpl, -1), func(m []string) string { return m[1] })
}

func checkAll(presets map[string]Preset) error {
	for _, name := range slices.Sorted(maps.Keys(presets)) {
		if name == PresetHMAC || name == PresetToken {
			continue
		}
		if err := presets[name].Check(); err != nil {
			return fmt.Errorf("preset %s: %w", name, err)
		}
	}
	return nil
}

func Names() []string { return append([]string{}, slices.Sorted(maps.Keys(loaded))...) }

type Verdict struct {
	Verified bool   `json:"verified"`
	Reason   string `json:"reason,omitempty"`
	ID       string `json:"id,omitempty"`
}

type Request struct {
	Method string
	URL    string
	Header http.Header
	Body   []byte
}

func signedVars(req Request, form, timestamp, id string) map[string]string {
	return map[string]string{"body": string(req.Body), "method": strings.ToUpper(req.Method), "url": req.URL, "timestamp": timestamp, "id": id, "form_sorted": form}
}

func payloadOf(tpl string, vars map[string]string) string {
	return rePlaceholder.ReplaceAllStringFunc(tpl, func(ph string) string { return vars[ph[1:len(ph)-1]] })
}

func formBody(p Preset, body []byte) string {
	if strings.Contains(p.Payload, "{form_sorted}") {
		return string(body)
	}
	return ""
}

type stamp struct {
	value string
	found bool
}

func stampOf(p Preset, secret string, h http.Header) stamp {
	sigHeader := h.Get(p.Header)
	if p.Timestamp == nil || secret == "" || sigHeader == "" {
		return stamp{}
	}
	value, found := extract(p.Timestamp, sigHeader, h)
	return stamp{value, found}
}

type signed struct {
	refusal string
	id      string
	payload string
}

type received struct {
	req       Request
	secret    string
	form      string
	stamp     stamp
	stampedAt time.Time
	stampErr  error
	now       time.Time
}

func prepare(p Preset, r received) signed {
	sigHeader := r.req.Header.Get(p.Header)
	switch {
	case r.secret == "":
		return signed{refusal: "no_secret"}
	case sigHeader == "":
		return signed{refusal: "missing_signature"}
	}
	if refusal := timeRefusal(p, r); refusal != "" {
		return signed{refusal: refusal}
	}
	if p.ID == nil {
		return signed{payload: payloadOf(p.Payload, signedVars(r.req, r.form, r.stamp.value, ""))}
	}
	id, ok := extract(p.ID, sigHeader, r.req.Header)
	if !ok {
		return signed{refusal: "missing_id"}
	}
	return signed{id: id, payload: payloadOf(p.Payload, signedVars(r.req, r.form, r.stamp.value, id))}
}

func timeRefusal(p Preset, r received) string {
	switch {
	case p.Timestamp == nil:
		return ""
	case !r.stamp.found:
		return "missing_timestamp"
	case p.ToleranceSeconds <= 0:
		return ""
	case r.stampErr != nil:
		return "bad_timestamp"
	}
	tolerance := time.Duration(p.ToleranceSeconds) * time.Second
	if d := r.now.Sub(r.stampedAt); d > tolerance || d < -tolerance {
		return "stale_timestamp"
	}
	return ""
}

func judge(p Preset, s signed, expected []byte, sigHeader string) Verdict {
	if s.refusal != "" {
		return Verdict{Reason: s.refusal}
	}
	matches := func(candidate string) bool {
		got, err := decode(p.Encoding, candidate)
		return err == nil && len(expected) > 0 && subtle.ConstantTimeCompare(got, expected) == 1
	}
	if slices.ContainsFunc(candidates(p, sigHeader), matches) {
		return Verdict{Verified: true, ID: s.id}
	}
	return Verdict{Reason: "signature_mismatch", ID: s.id}
}

func signatureHeader(p Preset, timestamp, sig string) string {
	switch {
	case p.SignaturePattern != "" && p.Timestamp != nil && p.Timestamp.From == "header":
		return "t=" + timestamp + "," + "v1=" + sig
	case p.SignaturePrefix != "":
		return p.SignaturePrefix + sig
	default:
		return sig
	}
}

func extract(src *HeaderSource, sigHeader string, h http.Header) (string, bool) {
	switch src.From {
	case "header_name":
		v := h.Get(src.Name)
		return v, v != ""
	case "header":
		re := regexp.MustCompile(src.Pattern)
		m := re.FindStringSubmatch(sigHeader)
		if len(m) < 2 {
			return "", false
		}
		return m[1], true
	}
	return "", false
}

func candidates(p Preset, sigHeader string) []string {
	if p.SignaturePattern != "" {
		re := regexp.MustCompile(p.SignaturePattern)
		matched := over.Keep(re.FindAllStringSubmatch(sigHeader, -1), func(m []string) bool { return len(m) > 1 })
		return over.Map(matched, func(m []string) string { return m[1] })
	}
	parts := strings.Fields(sigHeader)
	if p.SignaturePrefix == "" {
		return parts
	}
	prefixed := over.Keep(parts, func(part string) bool { return strings.HasPrefix(part, p.SignaturePrefix) })
	return over.Map(prefixed, func(part string) string { return strings.TrimPrefix(part, p.SignaturePrefix) })
}

func hasher(alg string) (func() hash.Hash, error) {
	switch alg {
	case "sha1":
		return sha1.New, nil
	case "sha256":
		return sha256.New, nil
	case "sha512":
		return sha512.New, nil
	}
	return nil, fmt.Errorf("algorithm %q is not sha1, sha256 or sha512", alg)
}

func decode(enc, s string) ([]byte, error) {
	if enc == "base64" {
		if b, err := base64.StdEncoding.DecodeString(s); err == nil {
			return b, nil
		}
		return base64.RawStdEncoding.DecodeString(s)
	}
	return hex.DecodeString(s)
}

func encode(enc string, b []byte) string {
	if enc == "base64" {
		return base64.StdEncoding.EncodeToString(b)
	}
	return hex.EncodeToString(b)
}

func sortedForm(values url.Values) string {
	return strings.Join(over.Flat(slices.Sorted(maps.Keys(values)), func(k string) []string {
		return over.Map(values[k], func(v string) string { return k + v })
	}), "")
}
