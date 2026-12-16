package names

import (
	"strings"
	"testing"
)

func TestLabelsAndHostnames(t *testing.T) {
	long := strings.Repeat("a", 64)
	cases := []struct {
		name string
		f    func(string) bool
		in   string
		want bool
	}{
		{"label", Label, "shop-1", true},
		{"label", Label, "-shop", false},
		{"label", Label, "shop-", false},
		{"label", Label, "Shop", false},
		{"label", Label, "a_b", false},
		{"label", Label, long[:63], true},
		{"label", Label, long, false},
		{"label", Label, "", false},
		{"record label", RecordLabel, "_dmarc", true},
		{"hostname", Hostname, "shop.example.com", true},
		{"hostname", Hostname, "localhost", false},
		{"hostname", Hostname, "*.acme.com", false},
		{"hostname", Hostname, "https://acme.com", false},
		{"hostname", Hostname, "95.217.38.236", false},
		{"hostname", Hostname, "xn--bcher-kva.de", true},
		{"hostname", Hostname, "shop.example.123", false},
		{"hostname", Hostname, "shop..example.com", false},
		{"hostname", Hostname, long + ".com", false},
		{"hostname", Hostname, strings.Repeat("a.", 127) + "com", false},
		{"record name", RecordName, "*.shop.example.com", true},
		{"record name", RecordName, "_acme-challenge.shop", true},
		{"record name", RecordName, "*", false},
		{"record name", RecordName, "a.*.b", false},
		{"app slug", AppSlug, "job-tracker", true},
		{"app slug", AppSlug, "1st-shop", true},
		{"app slug", AppSlug, "ab", false},
		{"app slug", AppSlug, "job--tracker", false},
		{"app slug", AppSlug, strings.Repeat("a", 41), false},
		{"org slug", OrgSlug, strings.Repeat("a", 30), true},
		{"org slug", OrgSlug, strings.Repeat("a", 31), false},
	}
	for _, c := range cases {
		if got := c.f(c.in); got != c.want {
			t.Errorf("%s(%q) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestJoinAlwaysMakesOneValidLabel(t *testing.T) {
	app, org, branch := strings.Repeat("a", AppSlugMax), strings.Repeat("o", OrgSlugMax), strings.Repeat("b", 30)
	cases := []struct {
		parts []string
		same  bool
	}{
		{[]string{"shop", "acme"}, true},
		{[]string{app, org}, false},
		{[]string{app, org, branch}, false},
		{[]string{app, branch}, false},
	}
	for _, c := range cases {
		got, whole := Join(c.parts...), strings.Join(c.parts, "--")
		if !Label(got) {
			t.Errorf("Join(%v) = %q, not a label", c.parts, got)
		}
		if (got == whole) != c.same {
			t.Errorf("Join(%v) = %q, kept whole: %v", c.parts, got, got == whole)
		}
	}
	if Join(app, org, branch) == Join(app, org, branch[:29]+"c") {
		t.Error("two labels cut to the same start fit to the same label")
	}
	if got := Fit(strings.Repeat("-", 80), 20); !Label(got) {
		t.Errorf("Fit of hyphens = %q", got)
	}
}
