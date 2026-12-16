package uismell

import (
	"reflect"
	"testing"
)

func kinds(s []Smell) []Kind {
	out := []Kind{}
	for _, x := range s {
		out = append(out, x.Kind)
	}
	return out
}

func TestLine(t *testing.T) {
	cases := []struct {
		in   string
		want []Kind
	}{
		{`<h1>Supercharge your team's workflow</h1>`, []Kind{Hype}},
		{`<p>Works seamlessly with your tools.</p>`, []Kind{Hype}},
		{`Import from Unleashed`, []Kind{}},
		{`Elevate your business`, []Kind{Hype}},
		{`elevated permissions`, []Kind{}},
		{`It's not just a dashboard, it's your command center.`, []Kind{Slogan}},
		{`Nothing to install, just a link.`, []Kind{}},
		{`h1 em { background: linear-gradient(92deg, #5eead4, #a78bfa); background-clip: text; }`, []Kind{GradientText, DiagonalGradient}},
		{`<span class="bg-clip-text text-transparent">`, []Kind{GradientText}},
		{`.cta { background: linear-gradient(135deg, #00023b, #313264); }`, []Kind{DiagonalGradient}},
		{`.hero { background: linear-gradient(to bottom right, red, blue); }`, []Kind{DiagonalGradient}},
		{`<div class="bg-gradient-to-br from-indigo-500 to-pink-500">`, []Kind{DiagonalGradient}},
		{`.fade { background: linear-gradient(180deg, transparent, var(--bg)); }`, []Kind{}},
		{`.mask { mask-image: linear-gradient(90deg, transparent, #000 12%); }`, []Kind{}},
		{`.skeleton { background: linear-gradient(90deg, var(--a) 25%, var(--b) 50%); }`, []Kind{}},
		{`.bar { background: repeating-linear-gradient(135deg, #99d5cc 0 4px, #c7e9e4 4px 8px); }`, []Kind{}},
		{`.blob::after { filter: blur(48px); }`, []Kind{Glow}},
		{`.soft { filter: blur(2px); }`, []Kind{}},
		{`.glass { backdrop-filter: blur(24px); }`, []Kind{}},
		{`<div class="absolute -z-10 blur-3xl bg-violet-400/30">`, []Kind{Glow}},
		{`.hero { background: radial-gradient(40rem 22rem at 18% 10%, color-mix(in oklab, var(--accent) 22%, transparent), transparent 70%); }`, []Kind{Glow}},
		{`.dots { background-image: radial-gradient(circle, rgba(20, 33, 61, 0.22) 1.1px, transparent 1.5px); }`, []Kind{}},
		{`mask-image: radial-gradient(ellipse 75% 65% at 50% 40%, #000 30%, transparent 78%);`, []Kind{}},
		{`<span class="animate-ping rounded-full bg-green-400">`, []Kind{Ping}},
		{`<div class="animate-pulse h-4">`, []Kind{}},
		{`:root { --accent: #6366F1; }`, []Kind{TemplatePurple}},
		{`const accent = "#7c3aed";`, []Kind{TemplatePurple}},
		{`const avatars = ["#7c3aed", "#2563eb"];`, []Kind{}},
		{`<button>🚀 Launch</button>`, []Kind{EmojiLabel}},
		{`<h2>✨ Smart workflows</h2>`, []Kind{EmojiLabel}},
		{`<p>Thanks 🎉</p>`, []Kind{}},
		{`<button aria-label="Remove">✕</button>`, []Kind{}},
	}
	for _, c := range cases {
		if got := kinds(Line(1, c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Line(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestUI(t *testing.T) {
	cases := map[string]bool{
		"src/App.tsx":          true,
		"public/site.css":      true,
		"templates/page.html":  true,
		"views/home.ejs":       true,
		"server/main.go":       false,
		"dist/app.min.js":      false,
		"types/global.d.ts":    false,
		"README.md":            false,
		"assets/logo.svg":      false,
		"pages/Index.SVELTE":   true,
		"app/templates/x.tmpl": true,
	}
	for in, want := range cases {
		if got := UI(in); got != want {
			t.Errorf("UI(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestDiff(t *testing.T) {
	diff := `diff --git a/site.css b/site.css
--- a/site.css
+++ b/site.css
@@ -10,0 +11,2 @@ body
+.hero { background: linear-gradient(135deg, #111, #333); }
+.plain { color: red; }
@@ -40 +42 @@ .x
-.old { filter: blur(40px); }
+.new { filter: blur(40px); }
diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1,0 +2 @@
+var s = "Supercharge"
diff --git a/gone.css b/gone.css
--- a/gone.css
+++ /dev/null
@@ -1 +0,0 @@
-.x { filter: blur(40px); }
`
	got := Diff(diff)
	want := []Hit{
		{File: "site.css", Smell: Smell{Line: 11, Kind: DiagonalGradient, Match: "linear-gradient(135deg"}},
		{File: "site.css", Smell: Smell{Line: 42, Kind: Glow, Match: "filter: blur(40px)"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Diff = %+v, want %+v", got, want)
	}
}
