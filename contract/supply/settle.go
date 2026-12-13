package supply

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Release struct {
	Version   string
	Published time.Time
	Yanked    bool
}

func ReleasesIn(a Answer) []Release {
	if a.Err != nil {
		return nil
	}
	switch a.Ask.Ecosystem {
	case NPM:
		return npmReleases(a.Body)
	case Crate:
		return crateReleases(a.Body)
	}
	return nil
}

func npmReleases(body []byte) []Release {
	var doc struct {
		Time map[string]string `json:"time"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	return slices.Collect(func(yield func(Release) bool) {
		for _, v := range slices.Sorted(maps.Keys(doc.Time)) {
			t, err := instant(doc.Time[v])
			if err != nil || v == "created" || v == "modified" {
				continue
			}
			if !yield(Release{Version: v, Published: t}) {
				return
			}
		}
	})
}

func crateReleases(body []byte) []Release {
	return slices.Collect(func(yield func(Release) bool) {
		for line := range strings.Lines(string(body)) {
			var e struct {
				Version string `json:"vers"`
				Pubtime string `json:"pubtime"`
				Yanked  bool   `json:"yanked"`
			}
			if json.Unmarshal([]byte(line), &e) != nil {
				continue
			}
			t, err := instant(e.Pubtime)
			if err != nil {
				continue
			}
			if !yield(Release{Version: e.Version, Published: t, Yanked: e.Yanked}) {
				return
			}
		}
	})
}

func SettleOn(current string, releases []Release, cutoff time.Time) string {
	now, ok := parseVersion(current)
	if !ok {
		return ""
	}
	fits := func(r Release) (version, bool) {
		v, ok := parseVersion(r.Version)
		return v, ok && !r.Yanked && !r.Published.After(cutoff) && v.series() == now.series() &&
			(v.pre == "" || now.pre != "") && v.compare(now) < 0
	}
	best, found := version{}, false
	for _, r := range releases {
		if v, ok := fits(r); ok && (!found || v.compare(best) > 0) {
			best, found = v, true
		}
	}
	if !found {
		return ""
	}
	return best.text
}

type version struct {
	parts [3]int
	pre   string
	text  string
}

func parseVersion(s string) (version, bool) {
	core, _, _ := strings.Cut(s, "+")
	nums, pre, _ := strings.Cut(core, "-")
	f := slices.Concat(strings.Split(nums, "."), []string{"0", "0"})
	if len(f) > 5 {
		return version{}, false
	}
	major, okMajor := versionPart(f[0])
	minor, okMinor := versionPart(f[1])
	patch, okPatch := versionPart(f[2])
	if !okMajor || !okMinor || !okPatch {
		return version{}, false
	}
	return version{parts: [3]int{major, minor, patch}, pre: pre, text: s}, true
}

func versionPart(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

func (v version) series() string {
	switch {
	case v.parts[0] > 0:
		return strconv.Itoa(v.parts[0])
	case v.parts[1] > 0:
		return "0." + strconv.Itoa(v.parts[1])
	}
	return "0.0." + strconv.Itoa(v.parts[2])
}

func (v version) compare(w version) int {
	if c := slices.Compare(v.parts[:], w.parts[:]); c != 0 {
		return c
	}
	switch {
	case v.pre == w.pre:
		return 0
	case v.pre == "":
		return 1
	case w.pre == "":
		return -1
	}
	return cmp.Compare(v.pre, w.pre)
}

func ReleasesURL(ecosystem, name string, r Registries) string {
	switch ecosystem {
	case PyPI:
		return r.PyPI + "/pypi/" + url.PathEscape(name) + "/json"
	}
	return askURL(Package{Ecosystem: ecosystem, Name: name}, r)
}

func ReleasesOf(ecosystem string, body []byte) []Release {
	switch ecosystem {
	case PyPI:
		return pypiReleases(body)
	}
	return ReleasesIn(Answer{Ask: Ask{Ecosystem: ecosystem}, Body: body})
}

type pypiFile struct {
	Uploaded string `json:"upload_time_iso_8601"`
	Yanked   bool   `json:"yanked"`
}

func pypiReleases(body []byte) []Release {
	var doc struct {
		Releases map[string][]pypiFile `json:"releases"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	return slices.Collect(func(yield func(Release) bool) {
		for _, v := range slices.Sorted(maps.Keys(doc.Releases)) {
			files := doc.Releases[v]
			times := slices.Collect(func(yield func(time.Time) bool) {
				for _, f := range files {
					if t, err := instant(f.Uploaded); err == nil && !yield(t) {
						return
					}
				}
			})
			if len(times) == 0 {
				continue
			}
			yanked := !slices.ContainsFunc(files, func(f pypiFile) bool { return !f.Yanked })
			if !yield(Release{Version: v, Published: slices.MinFunc(times, time.Time.Compare), Yanked: yanked}) {
				return
			}
		}
	})
}

func ReadyBySeries(releases []Release, cutoff time.Time) []Release {
	type parsed struct {
		r Release
		v version
	}
	ready := slices.Collect(func(yield func(parsed) bool) {
		for _, r := range releases {
			v, ok := parseVersion(r.Version)
			if ok && v.pre == "" && !r.Yanked && !r.Published.After(cutoff) && !yield(parsed{r, v}) {
				return
			}
		}
	})
	newest := slices.SortedFunc(slices.Values(ready), func(a, b parsed) int { return b.v.compare(a.v) })
	return slices.Collect(func(yield func(Release) bool) {
		for i, p := range newest {
			if i > 0 && newest[i-1].v.series() == p.v.series() {
				continue
			}
			if !yield(p.r) {
				return
			}
		}
	})
}
