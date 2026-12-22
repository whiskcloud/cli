package supply

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/whisk-run/contract/over"
)

type Options struct {
	Dir                string
	Base               string
	Head               string
	Days               int
	Now                time.Time
	NPM, GoProxy, PyPI string
	Crates             string
	Client             *http.Client
	Cache              *Cache
}

type Cache struct {
	mu   sync.Mutex
	seen map[string]time.Time
	max  int
}

func NewCache(max int) *Cache { return &Cache{seen: map[string]time.Time{}, max: max} }

type Result struct {
	Added    []Package `json:"added"`
	Problems []Problem `json:"problems"`
	Days     int       `json:"days"`
}

func parseAll(files map[string][]byte) ([]Package, error) {
	parsed := over.Map(slices.Sorted(maps.Keys(files)), func(n string) parsedFile {
		ps, err := Parse(n, files[n])
		return parsedFile{ps, err}
	})
	if i := slices.IndexFunc(parsed, func(p parsedFile) bool { return p.err != nil }); i >= 0 {
		return nil, parsed[i].err
	}
	return over.Flat(parsed, func(p parsedFile) []Package { return p.packages }), nil
}

type parsedFile struct {
	packages []Package
	err      error
}

func nowOr(set, clock time.Time) time.Time {
	if set.IsZero() {
		return clock
	}
	return set
}

func saysTrue(answer []byte) bool { return strings.TrimSpace(string(answer)) == "true" }

func inAllowDir(p string) bool { return strings.HasPrefix(p, AllowDir+"/") }

func keptPaths(list []byte, keep func(string) bool) []string {
	return over.Keep(strings.Split(string(list), "\x00"), func(p string) bool { return p != "" && keep(p) })
}

type fileRead struct {
	path string
	body []byte
	gone bool
	err  error
}

type reading struct {
	left   []string
	failed bool
}

func (r reading) more() bool { return !r.failed && len(r.left) > 0 }

func (r reading) after(read fileRead) reading {
	return reading{left: r.left[1:], failed: read.err != nil}
}

func filesRead(reads []fileRead) (map[string][]byte, error) {
	if i := slices.IndexFunc(reads, func(r fileRead) bool { return r.err != nil }); i >= 0 {
		return nil, reads[i].err
	}
	found := over.Keep(reads, func(r fileRead) bool { return !r.gone })
	return over.Table(found, func(r fileRead) (string, []byte) { return r.path, r.body }), nil
}
