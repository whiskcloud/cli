package platformpage

import "testing"

func TestNavigation(t *testing.T) {
	cases := []struct {
		name, method, mode, accept string
		navigation, page           bool
	}{
		{"a browser's navigation", "GET", "navigate", "text/html,application/xhtml+xml", true, true},
		{"an old browser's link", "GET", "", "text/html", true, true},
		{"a form post", "POST", "navigate", "text/html", true, true},
		{"a fetch", "GET", "cors", "application/json", false, false},
		{"a post asking for html without navigating", "POST", "", "text/html", false, false},
		{"a navigation asking for json too", "GET", "navigate", "text/html, application/json", true, false},
	}
	for _, c := range cases {
		if Navigation(c.method, c.mode, c.accept) != c.navigation || WantsPage(c.method, c.mode, c.accept) != c.page {
			t.Errorf("%s: Navigation %v WantsPage %v, want %v %v", c.name, Navigation(c.method, c.mode, c.accept), WantsPage(c.method, c.mode, c.accept), c.navigation, c.page)
		}
	}
	if Navigated(nil) || PageWanted(nil) {
		t.Error("no request navigated")
	}
}
