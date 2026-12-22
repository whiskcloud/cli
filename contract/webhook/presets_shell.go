//purity:shell

package webhook

import (
	"crypto/hmac"
	"net/url"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract"
)

var loaded = func() map[string]Preset {
	m, err := Load(contract.PresetsYAML)
	if err != nil {
		panic("webhook-presets.yaml: " + err.Error())
	}
	return m
}()

func Presets() map[string]Preset { return loaded }

func Load(src []byte) (map[string]Preset, error) {
	var raw map[string]Preset
	if err := yaml.Unmarshal(src, &raw); err != nil {
		return nil, err
	}
	if err := checkAll(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func Verify(p Preset, secret string, req Request, now time.Time) Verdict {
	at := stampOf(p, secret, req.Header)
	stampedAt, stampErr := parseTimestamp(at.value, p.TimestampFormat)
	s := prepare(p, received{req: req, secret: secret, form: formSorted(formBody(p, req.Body)), stamp: at, stampedAt: stampedAt, stampErr: stampErr, now: now})
	return judge(p, s, mac(p.Algorithm, secret, s.payload), req.Header.Get(p.Header))
}

func Sign(p Preset, secret string, req Request, timestamp, id string) string {
	payload := payloadOf(p.Payload, signedVars(req, formSorted(formBody(p, req.Body)), timestamp, id))
	return signatureHeader(p, timestamp, encode(p.Encoding, mac(p.Algorithm, secret, payload)))
}

func parseTimestamp(s, format string) (time.Time, error) {
	switch format {
	case "unix_ms":
		n, err := strconv.ParseInt(s, 10, 64)
		return time.UnixMilli(n), err
	case "rfc3339":
		return time.Parse(time.RFC3339, s)
	default:
		n, err := strconv.ParseInt(s, 10, 64)
		return time.Unix(n, 0), err
	}
}

func mac(alg, secret, payload string) []byte {
	h, err := hasher(alg)
	if err != nil {
		return nil
	}
	m := hmac.New(h, []byte(secret))
	m.Write([]byte(payload))
	return m.Sum(nil)
}

func formSorted(body string) string {
	values, err := url.ParseQuery(body)
	if err != nil {
		return ""
	}
	return sortedForm(values)
}
