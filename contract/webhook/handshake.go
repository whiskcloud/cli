package webhook

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"regexp"

	"github.com/whisk-run/contract/over"
)

type Handshake struct {
	Method string `yaml:"method,omitempty" json:"method,omitempty"`
	Query  string `yaml:"query" json:"query"`
}

var queryName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

func echoable(v string) bool {
	if len(v) == 0 || len(v) > 1024 {
		return false
	}
	return over.First(0, len(v), func(i int) bool { return v[i] < 0x21 || v[i] > 0x7e }) == len(v)
}

func (h Handshake) Check() error {
	if h.Method != "" && h.Method != http.MethodGet && h.Method != http.MethodPost {
		return errors.New("handshake.method is GET or POST")
	}
	if !queryName.MatchString(h.Query) {
		return errors.New("handshake.query is a query parameter name such as validationToken")
	}
	return nil
}

func (h Handshake) Echo(method string, q url.Values) (text string, ok bool) {
	want := cmp.Or(h.Method, http.MethodPost)
	vs := q[h.Query]
	if method != want || len(vs) != 1 || !echoable(vs[0]) {
		return "", false
	}
	return vs[0], true
}
