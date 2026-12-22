package shell

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"time"
)

const longest = time.Hour

type Call struct {
	Method  string
	URL     string
	Header  map[string]string
	Body    string
	Timeout time.Duration
	Limit   int64
}

type Reply struct {
	Status int
	Header http.Header
	Body   []byte
}

func (c Call) names() []string { return slices.Sorted(maps.Keys(c.Header)) }

func (c Call) within() time.Duration { return cmp.Or(c.Timeout, longest) }
