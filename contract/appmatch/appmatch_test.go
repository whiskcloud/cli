package appmatch

import (
	"slices"
	"testing"
)

func TestScore(t *testing.T) {
	cases := []struct {
		query string
		app   App
		want  int
	}{
		{"the hark app", App{Slug: "hark", Name: "Hark"}, Exact},
		{"Hark", App{Slug: "hark-audio", Name: "Hark audiobooks"}, Contains},
		{"job tracker", App{Slug: "job-tracker", Name: "Jobs"}, Exact},
		{"tracker for jobs", App{Slug: "jobs", Name: "Tracker for jobs"}, Exact},
		{"jobs board", App{Slug: "listings", Name: "Board of open jobs"}, AllWords},
		{"harkk", App{Slug: "hark", Name: "Hark"}, Contains},
		{"invocies", App{Slug: "invoices", Name: "Invoices"}, Misspelt},
		{"crm", App{Slug: "hark", Name: "Hark"}, 0},
		{"app", App{Slug: "app", Name: "App"}, Exact},
		{"", App{Slug: "hark", Name: "Hark"}, 0},
		{"ab", App{Slug: "xy", Name: "Xy"}, 0},
	}
	for _, c := range cases {
		if got := Score(c.query, c.app); got != c.want {
			t.Errorf("Score(%q, %v) = %d, want %d", c.query, c.app, got, c.want)
		}
	}
}

func TestFind(t *testing.T) {
	apps := []App{{Org: "b", Slug: "hark-old", Name: "Old"}, {Org: "a", Slug: "crm", Name: "CRM"}, {Org: "a", Slug: "hark", Name: "Hark"}, {Org: "a", Slug: "hark-old", Name: "Old"}}
	got := Find("hark", apps)
	slugs := []string{}
	for _, m := range got {
		slugs = append(slugs, m.App.Org+"/"+m.App.Slug)
	}
	if want := []string{"a/hark", "a/hark-old", "b/hark-old"}; !slices.Equal(slugs, want) {
		t.Errorf("Find = %v, want %v", slugs, want)
	}
}
