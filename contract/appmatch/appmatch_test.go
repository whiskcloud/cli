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
		{"the booking app", App{Slug: "booking", Name: "Booking"}, Exact},
		{"Booking", App{Slug: "booking-audio", Name: "Booking audiobooks"}, Contains},
		{"job tracker", App{Slug: "job-tracker", Name: "Jobs"}, Exact},
		{"tracker for jobs", App{Slug: "jobs", Name: "Tracker for jobs"}, Exact},
		{"jobs board", App{Slug: "listings", Name: "Board of open jobs"}, AllWords},
		{"bookingk", App{Slug: "booking", Name: "Booking"}, Contains},
		{"invocies", App{Slug: "invoices", Name: "Invoices"}, Misspelt},
		{"crm", App{Slug: "booking", Name: "Booking"}, 0},
		{"app", App{Slug: "app", Name: "App"}, Exact},
		{"", App{Slug: "booking", Name: "Booking"}, 0},
		{"ab", App{Slug: "xy", Name: "Xy"}, 0},
	}
	for _, c := range cases {
		if got := Score(c.query, c.app); got != c.want {
			t.Errorf("Score(%q, %v) = %d, want %d", c.query, c.app, got, c.want)
		}
	}
}

func TestFind(t *testing.T) {
	apps := []App{{Org: "b", Slug: "booking-old", Name: "Old"}, {Org: "a", Slug: "crm", Name: "CRM"}, {Org: "a", Slug: "booking", Name: "Booking"}, {Org: "a", Slug: "booking-old", Name: "Old"}}
	got := Find("booking", apps)
	slugs := []string{}
	for _, m := range got {
		slugs = append(slugs, m.App.Org+"/"+m.App.Slug)
	}
	if want := []string{"a/booking", "a/booking-old", "b/booking-old"}; !slices.Equal(slugs, want) {
		t.Errorf("Find = %v, want %v", slugs, want)
	}
}
