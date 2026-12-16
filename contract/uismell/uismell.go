package uismell

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

//whisk:enum
type Kind string

const (
	Hype             Kind = "hype"
	Slogan           Kind = "slogan"
	GradientText     Kind = "gradient_text"
	DiagonalGradient Kind = "diagonal_gradient"
	Glow             Kind = "glow"
	Ping             Kind = "ping"
	TemplatePurple   Kind = "template_purple"
	EmojiLabel       Kind = "emoji_label"
)

type Smell struct {
	Line  int    `json:"line"`
	Kind  Kind   `json:"kind"`
	Match string `json:"match"`
}

var Says = map[Kind]string{
	Hype:             "a hype word that says nothing about what the page does",
	Slogan:           "a \"not just X\" slogan",
	GradientText:     "gradient-filled text",
	DiagonalGradient: "a decorative diagonal gradient",
	Glow:             "a blurred glow or blob behind the content",
	Ping:             "a radar dot that pulses for no change in state",
	TemplatePurple:   "the template indigo or violet as the brand colour",
	EmojiLabel:       "an emoji in a heading or button",
}

var Fixes = map[Kind]string{
	Hype:             "Say what the person can do, in plain words.",
	Slogan:           "Say what it is in one plain sentence.",
	GradientText:     "Use one solid text colour.",
	DiagonalGradient: "Use one flat colour.",
	Glow:             "Remove it; let spacing and type size carry the layout.",
	Ping:             "Animate only something in progress, and show a still mark otherwise.",
	TemplatePurple:   "Pick one accent from the business's own brand.",
	EmojiLabel:       "Use words, or one icon from a single icon set.",
}

type pattern struct {
	kind Kind
	re   *regexp.Regexp
}

const purples = `#(?:6366f1|8b5cf6|7c3aed|4f46e5|a855f7|9333ea)\b`

var patterns = []pattern{
	{Hype, regexp.MustCompile(`(?i)\b(supercharg(?:e|es|ed|ing)|unleash(?:es|ing)?|seamless(?:ly)?|empower(?:s|ing|ment)?|effortless(?:ly)?|cutting[- ]edge|next[- ]generation|game[- ]chang(?:er|ing)|revolutioni[sz](?:e|es|ed|ing)|blazing[- ]fast|turbocharg(?:e|es|ed|ing)|world[- ]class|best[- ]in[- ]class|elevate(?:s)? your|unlock (?:your|the) (?:full )?(?:power|potential))\b`)},
	{Slogan, regexp.MustCompile(`(?i)\b(not just (?:a|an|another|the|your)|more than just (?:a|an))\b`)},
	{GradientText, regexp.MustCompile(`(?i)(background-clip\s*:\s*text|\bbg-clip-text\b)`)},
	{DiagonalGradient, regexp.MustCompile(`(?i)(?:^|[^-\w])(linear-gradient\(\s*(-?\d+(?:\.\d+)?)deg|linear-gradient\(\s*to (?:top|bottom) (?:left|right)|\bbg-(?:gradient|linear)-to-(?:tr|tl|br|bl)\b|\bbg-linear-(\d+)\b)`)},
	{Glow, regexp.MustCompile(`(?i)(?:^|[^-\w])(filter\s*:\s*blur\(\s*(\d+(?:\.\d+)?)(px|rem|em)\s*\)|\bblur-(?:2xl|3xl)\b|\bblur-\[(\d+)px\])`)},
	{Ping, regexp.MustCompile(`\b(animate-ping)\b`)},
	{TemplatePurple, regexp.MustCompile(`(?i)(--(?:accent|primary|brand)[\w-]*\s*:\s*` + purples + `|\b(?:accent|primary|brand)(?:Colou?r)?\s*[:=]\s*["'` + "`" + `]` + purples + `)`)},
}

func number(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	return map[bool]float64{true: f}[err == nil]
}

func diagonal(m []string) bool {
	angle := m[2] + m[3]
	f := number(angle)
	return angle == "" || f != float64(int(f)) || int(f)%90 != 0
}

func blurred(m []string) bool {
	px := map[bool]float64{true: number(m[2]), false: number(m[2]) * 16}[m[3] == "px"]
	return map[bool]bool{true: number(m[4]) >= 16, false: m[2] == "" || px >= 16}[m[4] != ""]
}

func keep(k Kind, m []string) bool {
	switch k {
	case DiagonalGradient:
		return diagonal(m)
	case Glow:
		return blurred(m)
	case Hype, Slogan, GradientText, Ping, TemplatePurple, EmojiLabel:
		return true
	}
	return true
}

var radial = regexp.MustCompile(`(?i)(?:^|[^-\w])(radial-gradient)\(`)

var dotStop = regexp.MustCompile(`(?i)\b[0-2](?:\.\d+)?px\b`)

var mask = regexp.MustCompile(`(?i)mask(?:-image)?\s*:`)

func radialGlow(text string) bool {
	return radial.MatchString(text) && !mask.MatchString(text) && !dotStop.MatchString(text)
}

var labelTag = regexp.MustCompile(`(?i)<(h[1-6]|button|Button|title)\b`)

func emoji(r rune) bool {
	switch {
	case r >= 0x1F300 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x26FF:
		return true
	case r == 0x2728 || r == 0x2B50 || r == 0x2705 || r == 0x274C || r == 0x2764:
		return true
	}
	return false
}

func firstEmoji(s string) string {
	i := strings.IndexFunc(s, emoji)
	if i < 0 {
		return ""
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return string(r)
}

func matches(n int, text string, p pattern) []Smell {
	return slices.Collect(func(yield func(Smell) bool) {
		for _, m := range p.re.FindAllStringSubmatch(text, -1) {
			if keep(p.kind, m) && !yield(Smell{Line: n, Kind: p.kind, Match: strings.TrimSpace(m[1])}) {
				return
			}
		}
	})
}

func Line(n int, text string) []Smell {
	byPattern := slices.Collect(func(yield func(Smell) bool) {
		for _, p := range patterns {
			for _, s := range matches(n, text, p) {
				if !yield(s) {
					return
				}
			}
		}
	})
	glow := map[bool][]Smell{true: {{Line: n, Kind: Glow, Match: "radial-gradient"}}}[radialGlow(text)]
	e := firstEmoji(text)
	label := map[bool][]Smell{true: {{Line: n, Kind: EmojiLabel, Match: e}}}[labelTag.MatchString(text) && e != ""]
	return slices.Concat([]Smell{}, byPattern, glow, label)
}

func File(content string) []Smell {
	return slices.Collect(func(yield func(Smell) bool) {
		for i, l := range strings.Split(content, "\n") {
			for _, s := range Line(i+1, l) {
				if !yield(s) {
					return
				}
			}
		}
	})
}

var uiExt = map[string]bool{
	".html": true, ".htm": true, ".css": true, ".scss": true, ".sass": true, ".less": true,
	".tsx": true, ".jsx": true, ".ts": true, ".js": true, ".mjs": true,
	".vue": true, ".svelte": true, ".astro": true, ".njk": true, ".hbs": true, ".ejs": true,
	".erb": true, ".jinja": true, ".jinja2": true, ".j2": true, ".tmpl": true, ".gohtml": true, ".templ": true,
	".liquid": true, ".twig": true, ".php": true, ".mdx": true,
}

func UI(path string) bool {
	if strings.HasSuffix(path, ".min.js") || strings.HasSuffix(path, ".min.css") || strings.HasSuffix(path, ".d.ts") {
		return false
	}
	i := strings.LastIndex(path, ".")
	return i >= 0 && uiExt[strings.ToLower(path[i:])]
}

type Hit struct {
	File string `json:"file"`
	Smell
}

var hunk = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func counted(l string) bool { return strings.HasPrefix(l, "+") || strings.HasPrefix(l, " ") }

func hunkStart(header string) int {
	m := hunk.FindStringSubmatch(header)
	if m == nil {
		return 0
	}
	return int(number(m[1]))
}

func hunkHits(file string, h string) []Hit {
	lines := strings.Split(h, "\n")
	start := hunkStart(lines[0])
	body := lines[1:]
	return slices.Collect(func(yield func(Hit) bool) {
		for j, l := range body {
			if !strings.HasPrefix(l, "+") {
				continue
			}
			at := start + len(slices.Collect(func(y func(string) bool) {
				for _, b := range body[:j] {
					if counted(b) && !y(b) {
						return
					}
				}
			}))
			for _, s := range Line(at, l[1:]) {
				if !yield(Hit{File: file, Smell: s}) {
					return
				}
			}
		}
	})
}

func fileHits(chunk string) []Hit {
	head, rest, _ := strings.Cut(chunk, "\n")
	file := strings.TrimPrefix(strings.TrimSpace(head), "b/")
	hunks := strings.Split("\n"+rest, "\n@@")
	return slices.Collect(func(yield func(Hit) bool) {
		for _, h := range hunks[1:] {
			for _, x := range hunkHits(file, "@@"+h) {
				if !yield(x) {
					return
				}
			}
		}
	})
}

func Diff(unified string) []Hit {
	chunks := strings.Split("\n"+unified, "\n+++ ")
	return slices.Collect(func(yield func(Hit) bool) {
		for _, c := range chunks[1:] {
			head, _, _ := strings.Cut(c, "\n")
			if !UI(strings.TrimPrefix(strings.TrimSpace(head), "b/")) {
				continue
			}
			for _, x := range fileHits(c) {
				if !yield(x) {
					return
				}
			}
		}
	})
}

type Report struct {
	Text string
	Code int
}

func Reported(hits []Hit) Report {
	lines := slices.Collect(func(yield func(string) bool) {
		for _, h := range hits {
			if !yield(fmt.Sprintf("%s:%d: UI_SMELL: %s (%s). Fix: %s\n", h.File, h.Line, Says[h.Kind], h.Match, Fixes[h.Kind])) {
				return
			}
		}
	})
	return Report{Text: strings.Join(lines, ""), Code: map[bool]int{true: 1}[len(hits) > 0]}
}
