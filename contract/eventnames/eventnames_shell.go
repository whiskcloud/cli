//purity:shell

package eventnames

import (
	"bytes"
	"encoding/json"
)

func Scheduled(appID string, body []byte) ([]byte, bool) {
	v, _, ok := decode(body)
	if !ok {
		return body, false
	}
	out, changed := scheduled(appID, v)
	if !changed {
		return body, false
	}
	return encode(out, body)
}

func Strip(appID string, body []byte) ([]byte, bool) {
	v, _, ok := decode(body)
	if !ok {
		return body, false
	}
	out, changed := stripped(appID, v)
	if !changed {
		return body, false
	}
	return encode(out, body)
}

func PrefixWaits(appID string, body []byte) ([]byte, bool) {
	v, dropped, ok := decode(body)
	if !ok {
		return body, false
	}
	ops, changed := prefixedWaits(appID, v, dropped)
	if !changed {
		return body, false
	}
	return encode(ops, body)
}

func PrefixCheckpointWaits(appID string, body []byte) ([]byte, bool) {
	v, dropped, ok := decode(body)
	if !ok {
		return body, false
	}
	call, changed := prefixedCheckpoint(appID, v, dropped)
	if !changed {
		return body, false
	}
	return encode(call, body)
}

func encode(v any, original []byte) ([]byte, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return original, false
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), true
}

func decode(body []byte) (any, bool, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	v, dropped, err := decodeValue(dec)
	if err != nil {
		return nil, false, false
	}
	return v, dropped, true
}
