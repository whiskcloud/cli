package supply

import (
	"testing"
	"time"
)

func TestSettleOn(t *testing.T) {
	cutoff := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	old, fresh := cutoff.Add(-time.Hour), cutoff.Add(time.Hour)
	rs := []Release{
		{Version: "0.4.44", Published: old},
		{Version: "0.4.45", Published: old},
		{Version: "0.4.46", Published: fresh},
		{Version: "0.4.47-rc.1", Published: old},
		{Version: "0.3.9", Published: old},
		{Version: "0.5.0", Published: old},
		{Version: "1.2.0", Published: old},
		{Version: "1.3.0", Published: old, Yanked: true},
		{Version: "1.4.0", Published: fresh},
		{Version: "0.0.3", Published: old},
		{Version: "0.0.4", Published: fresh},
		{Version: "2.0.0-beta.1", Published: old},
		{Version: "2.0.0-beta.2", Published: fresh},
	}
	for _, c := range []struct{ name, current, want string }{
		{"the newest old enough in the series", "0.4.46", "0.4.45"},
		{"a 0.x series is its minor", "0.4.44", ""},
		{"yanked is skipped", "1.4.0", "1.2.0"},
		{"a 0.0.x series is its patch", "0.0.4", ""},
		{"a prerelease settles on a prerelease", "2.0.0-beta.2", "2.0.0-beta.1"},
		{"build metadata is not part of the order", "0.4.46+build.7", "0.4.45"},
		{"not semver", "latest", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SettleOn(c.current, rs, cutoff); got != c.want {
				t.Fatalf("SettleOn(%q) = %q, want %q", c.current, got, c.want)
			}
		})
	}
}

func TestReleasesInEachRegistry(t *testing.T) {
	crates := Answer{Ask: Ask{Ecosystem: Crate}, Body: []byte(
		`{"name":"chrono","vers":"0.4.45","pubtime":"2026-11-01T00:00:00Z","yanked":false}` + "\n" +
			`{"name":"chrono","vers":"0.4.46","pubtime":"2026-12-12T00:00:00Z","yanked":true}` + "\n" +
			`{"name":"chrono","vers":"0.4.1"}` + "\n")}
	npm := Answer{Ask: Ask{Ecosystem: NPM}, Body: []byte(
		`{"time":{"created":"2020-01-01T00:00:00Z","modified":"2026-12-12T00:00:00Z","1.0.0":"2026-11-01T00:00:00Z"}}`)}
	for _, c := range []struct {
		name string
		a    Answer
		want []Release
	}{
		{"crates.io lines with a publish time", crates, []Release{
			{Version: "0.4.45", Published: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
			{Version: "0.4.46", Published: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), Yanked: true},
		}},
		{"npm times without created and modified", npm, []Release{
			{Version: "1.0.0", Published: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
		}},
		{"PyPI answers one version at a time", Answer{Ask: Ask{Ecosystem: PyPI}, Body: []byte(`{}`)}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ReleasesIn(c.a)
			if len(got) != len(c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			for i := range got {
				if got[i].Version != c.want[i].Version || !got[i].Published.Equal(c.want[i].Published) || got[i].Yanked != c.want[i].Yanked {
					t.Fatalf("got %+v, want %+v", got, c.want)
				}
			}
		})
	}
}

func TestDecideNamesTheVersionToSettleOn(t *testing.T) {
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	p := Package{Ecosystem: Crate, Name: "chrono", Version: "0.4.46", Lockfile: "Cargo.lock"}
	ages := map[string]Age{AgeKey(p): {Published: now.Add(-time.Hour), Releases: []Release{
		{Version: "0.4.45", Published: now.Add(-30 * 24 * time.Hour)},
		{Version: "0.4.46", Published: now.Add(-time.Hour)},
	}}}
	got := Decide([]Package{p}, ages, nil, now, 7)
	if len(got) != 1 || got[0].Settle != "0.4.45" {
		t.Fatalf("got %+v", got)
	}
}

func TestReadyBySeriesNamesTheNewestOldEnoughOfEach(t *testing.T) {
	cutoff := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	old, fresh := cutoff.Add(-time.Hour), cutoff.Add(time.Hour)
	pypi := []byte(`{"releases":{
		"2.32.3":[{"upload_time_iso_8601":"2026-11-01T00:00:00.000000Z","yanked":false}],
		"2.33.0":[{"upload_time_iso_8601":"2026-12-10T00:00:00.000000Z","yanked":false}],
		"2.31":[{"upload_time_iso_8601":"2026-10-01T00:00:00Z","yanked":false},{"upload_time_iso_8601":"2026-09-01T00:00:00Z","yanked":false}],
		"2.30.0":[{"upload_time_iso_8601":"2026-08-01T00:00:00Z","yanked":true}],
		"1.0":[],
		"3.0.0rc1":[{"upload_time_iso_8601":"2026-10-01T00:00:00Z","yanked":false}]}}`)
	for _, c := range []struct {
		name     string
		releases []Release
		want     []string
	}{
		{"crates by series", []Release{
			{Version: "0.4.46", Published: fresh}, {Version: "0.4.45", Published: old}, {Version: "0.4.44", Published: old},
			{Version: "0.3.9", Published: old}, {Version: "1.0.0-rc.1", Published: old}, {Version: "1.1.0", Published: old, Yanked: true},
		}, []string{"0.4.45", "0.3.9"}},
		{"PyPI, earliest upload and two-part versions", ReleasesOf(PyPI, pypi), []string{"2.32.3"}},
		{"nothing old enough", []Release{{Version: "1.0.0", Published: fresh}}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ReadyBySeries(c.releases, cutoff)
			versions := []string{}
			for _, r := range got {
				versions = append(versions, r.Version)
			}
			if len(versions) != len(c.want) || (len(c.want) > 0 && versions[0] != c.want[0]) {
				t.Fatalf("got %v, want %v", versions, c.want)
			}
		})
	}
}
