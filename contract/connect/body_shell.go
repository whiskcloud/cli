//purity:shell

package connect

import (
	"bytes"
	"encoding/json"
	"io"
)

func DecodeBody(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, ErrBodyNotJSON
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ErrBodyNotJSON
	}
	return doc, nil
}

func EncodeBody(doc any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, ErrBodyNotJSON
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}
