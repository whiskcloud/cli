package supply

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/whisk-run/contract/run"
)

type Registries struct {
	NPM, Go, PyPI, Crates string
}

func RegistriesOf(o Options) Registries {
	return Registries{
		NPM:    registryOr(o.NPM, "https://registry.npmjs.org"),
		Go:     registryOr(o.GoProxy, "https://proxy.golang.org"),
		PyPI:   registryOr(o.PyPI, "https://pypi.org"),
		Crates: registryOr(o.Crates, "https://index.crates.io"),
	}
}

func registryOr(v, fallback string) string { return cmp.Or(strings.TrimSuffix(v, "/"), fallback) }

type Ask struct {
	Ecosystem, Name string
	Versions        []string
	URL             string
}

func AsksFor(ps []Package, known map[string]time.Time, r Registries) []Ask {
	pending := slices.Collect(func(yield func(Package) bool) {
		for _, p := range ps {
			if _, ok := known[AgeKey(p)]; !ok && !yield(p) {
				return
			}
		}
	})
	keys := askKeys(pending)
	return slices.Collect(func(yield func(Ask) bool) {
		for _, k := range keys {
			if !yield(askOf(k, pending, r)) {
				return
			}
		}
	})
}

func askKeys(ps []Package) []string {
	set := map[string]bool{}
	for _, p := range ps {
		set[askKey(p)] = true
	}
	return slices.Sorted(maps.Keys(set))
}

func askOf(key string, pending []Package, r Registries) Ask {
	same := slices.Collect(func(yield func(Package) bool) {
		for _, p := range pending {
			if askKey(p) == key && !yield(p) {
				return
			}
		}
	})
	first := same[0]
	return Ask{
		Ecosystem: first.Ecosystem,
		Name:      first.Name,
		URL:       askURL(first, r),
		Versions: slices.Collect(func(yield func(string) bool) {
			for _, p := range same {
				if !yield(p.Version) {
					return
				}
			}
		}),
	}
}

func askKey(p Package) string {
	switch p.Ecosystem {
	case NPM, Crate:
		return p.Ecosystem + " " + p.Name
	}
	return AgeKey(p)
}

func askURL(p Package, r Registries) string {
	switch p.Ecosystem {
	case NPM:
		return r.NPM + "/" + strings.Replace(url.PathEscape(p.Name), "%40", "@", 1)
	case Go:
		return r.Go + "/" + goEscape(p.Name) + "/@v/" + goEscape(p.Version) + ".info"
	case PyPI:
		return r.PyPI + "/pypi/" + url.PathEscape(p.Name) + "/" + url.PathEscape(p.Version) + "/json"
	case Crate:
		return r.Crates + "/" + cratePath(strings.ToLower(p.Name))
	}
	return ""
}

func cratePath(name string) string {
	switch len(name) {
	case 1, 2:
		return fmt.Sprint(len(name)) + "/" + name
	case 3:
		return "3/" + name[:1] + "/" + name
	}
	return name[:2] + "/" + name[2:4] + "/" + name
}

func goEscape(s string) string {
	return strings.Join(slices.Collect(func(yield func(string) bool) {
		for _, r := range s {
			if !yield(goEscapeRune(r)) {
				return
			}
		}
	}), "")
}

func goEscapeRune(r rune) string {
	if unicode.IsUpper(r) {
		return "!" + string(unicode.ToLower(r))
	}
	return string(r)
}

type Answer struct {
	Ask  Ask
	Body []byte
	Err  error
}

func AgesOf(known map[string]time.Time, answers []Answer) map[string]Age {
	out := map[string]Age{}
	for k, t := range known {
		out[k] = Age{Published: t}
	}
	for _, a := range answers {
		releases := ReleasesIn(a)
		for _, v := range a.Ask.Versions {
			t, err := publishedIn(a, v)
			out[AgeKey(Package{Ecosystem: a.Ask.Ecosystem, Name: a.Ask.Name, Version: v})] = withReleases(ageOf(t, err), releases)
		}
	}
	return out
}

func Learned(ages map[string]Age) map[string]time.Time {
	out := map[string]time.Time{}
	for k, a := range ages {
		if a.Err == "" && !a.Published.IsZero() {
			out[k] = a.Published
		}
	}
	return out
}

func withReleases(a Age, releases []Release) Age {
	return Age{Published: a.Published, Err: a.Err, Releases: releases}
}

func ageOf(t time.Time, err error) Age {
	if err != nil {
		return Age{Err: err.Error()}
	}
	return Age{Published: t}
}

func publishedIn(a Answer, version string) (time.Time, error) {
	if a.Err != nil {
		return time.Time{}, a.Err
	}
	switch a.Ask.Ecosystem {
	case NPM:
		return npmPublished(a.Body, a.Ask.URL, a.Ask.Name, version)
	case Go:
		return goPublished(a.Body, a.Ask.URL, version)
	case PyPI:
		return pypiPublished(a.Body, a.Ask.URL, a.Ask.Name, version)
	case Crate:
		return cratePublished(a.Body, a.Ask.Name, version)
	}
	return time.Time{}, fmt.Errorf("the check does not know the %s registry", a.Ask.Ecosystem)
}

func npmPublished(body []byte, u, name, version string) (time.Time, error) {
	var doc struct {
		Time map[string]string `json:"time"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return time.Time{}, fmt.Errorf("%s did not answer JSON: %w", u, err)
	}
	t, err := instant(doc.Time[version])
	if err != nil {
		return time.Time{}, fmt.Errorf("the npm registry lists no version %s of %s", version, name)
	}
	return t, nil
}

func goPublished(body []byte, u, version string) (time.Time, error) {
	var info struct {
		Time string `json:"Time"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return time.Time{}, fmt.Errorf("%s did not answer JSON: %w", u, err)
	}
	t, err := instant(info.Time)
	if err != nil {
		return PseudoTime(version), nil
	}
	return t, nil
}

func pypiPublished(body []byte, u, name, version string) (time.Time, error) {
	var doc struct {
		URLs []struct {
			Uploaded string `json:"upload_time_iso_8601"`
		} `json:"urls"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return time.Time{}, fmt.Errorf("%s did not answer JSON: %w", u, err)
	}
	uploads := slices.Collect(func(yield func(time.Time) bool) {
		for _, f := range doc.URLs {
			if t, err := instant(f.Uploaded); err == nil && !yield(t) {
				return
			}
		}
	})
	if len(uploads) == 0 {
		return time.Time{}, fmt.Errorf("PyPI lists no files for %s %s", name, version)
	}
	return slices.MinFunc(uploads, time.Time.Compare), nil
}

func cratePublished(body []byte, name, version string) (time.Time, error) {
	for line := range strings.Lines(string(body)) {
		var e struct {
			Version string `json:"vers"`
			Pubtime string `json:"pubtime"`
		}
		if json.Unmarshal([]byte(line), &e) != nil || e.Version != version {
			continue
		}
		if t, err := instant(e.Pubtime); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("the crates.io index does not say when %s %s was published", name, version)
}

func instant(s string) (time.Time, error) { return time.ParseInLocation(time.RFC3339, s, time.UTC) }

func getRequest(ctx context.Context, target *url.URL) *http.Request {
	return (&http.Request{
		Method:     http.MethodGet,
		URL:        target,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Host:       target.Host,
		Header: http.Header{
			"Accept":     {"application/json"},
			"User-Agent": {"whisk-supply-check"},
		},
	}).WithContext(ctx)
}

func statusProblem(u string, status int) error {
	switch {
	case status == http.StatusOK:
		return nil
	case status == http.StatusNotFound || status == http.StatusGone:
		return fmt.Errorf("%s answered %d: the registry does not have it", u, status)
	}
	return run.Retryable(fmt.Errorf("%s answered %d", u, status))
}

func clientOr(c, fallback *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return fallback
}

func admitted(seen, found map[string]time.Time, limit int) map[string]time.Time {
	out := map[string]time.Time{}
	if len(seen)+len(found) <= limit {
		for k, t := range seen {
			out[k] = t
		}
	}
	for k, t := range found {
		out[k] = t
	}
	return out
}
