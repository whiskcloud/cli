package doctor

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/over"
)

type tracker struct {
	Name  string
	Signs []string
	Needs []cspNeed
}

type cspNeed struct {
	Directive, Scheme, Host, Source string
}

var trackers = []tracker{
	{"Google Analytics", []string{"googletagmanager.com", "google-analytics.com", "@next/third-parties/google", "react-ga4"}, []cspNeed{
		{"script-src", "", "www.googletagmanager.com", "https://www.googletagmanager.com"},
		{"connect-src", "", "www.google-analytics.com", "https://*.google-analytics.com"},
		{"connect-src", "", "region1.google-analytics.com", "https://*.google-analytics.com"},
		{"connect-src", "", "region1.analytics.google.com", "https://*.analytics.google.com"},
		{"connect-src", "", "www.googletagmanager.com", "https://www.googletagmanager.com"},
		{"img-src", "", "www.google-analytics.com", "https://*.google-analytics.com"},
		{"img-src", "", "www.googletagmanager.com", "https://www.googletagmanager.com"},
	}},
	{"PostHog", []string{"posthog.com"}, []cspNeed{
		{"script-src", "", "us-assets.i.posthog.com", "https://*.posthog.com"},
		{"connect-src", "", "us.i.posthog.com", "https://*.posthog.com"},
	}},
	{"Plausible", []string{"plausible.io"}, []cspNeed{
		{"script-src", "", "plausible.io", "https://plausible.io"},
		{"connect-src", "", "plausible.io", "https://plausible.io"},
	}},
	{"Fathom", []string{"usefathom.com", "fathom-client"}, []cspNeed{
		{"script-src", "", "cdn.usefathom.com", "https://cdn.usefathom.com"},
		{"connect-src", "", "cdn.usefathom.com", "https://cdn.usefathom.com"},
	}},
	{"Microsoft Clarity", []string{"clarity.ms"}, []cspNeed{
		{"script-src", "", "www.clarity.ms", "https://*.clarity.ms"},
		{"connect-src", "", "a.clarity.ms", "https://*.clarity.ms"},
		{"img-src", "", "c.clarity.ms", "https://*.clarity.ms"},
	}},
	{"Hotjar", []string{"hotjar.com", "@hotjar/browser"}, []cspNeed{
		{"script-src", "", "static.hotjar.com", "https://*.hotjar.com"},
		{"connect-src", "", "in.hotjar.com", "https://*.hotjar.com"},
		{"connect-src", "", "content.hotjar.io", "https://*.hotjar.io"},
		{"connect-src", "wss", "ws.hotjar.com", "wss://*.hotjar.com"},
	}},
}

var cspFallback = map[string][]string{
	"script-src":  {"script-src-elem", "script-src", "default-src"},
	"connect-src": {"connect-src", "default-src"},
	"img-src":     {"img-src", "default-src"},
}

type policy map[string][]string

func parsePolicy(text string) policy {
	parts := strings.Split(text, ";")
	backwards := over.MapAt(parts, func(i int, _ string) []string { return strings.Fields(parts[len(parts)-1-i]) })
	return over.Table(over.Keep(backwards, func(f []string) bool { return len(f) > 0 }), func(f []string) (string, []string) {
		return strings.ToLower(f[0]), f[1:]
	})
}

func (p policy) allows(d, scheme, host string) bool {
	for _, name := range cspFallback[d] {
		if sources, ok := p[name]; ok {
			return slices.ContainsFunc(sources, func(s string) bool { return sourceAllows(s, scheme, host) })
		}
	}
	return true
}

func sourceAllows(src, scheme, host string) bool {
	s := strings.ToLower(strings.TrimSpace(src))
	switch {
	case s == "" || strings.HasPrefix(s, "'"):
		return false
	case s == "*":
		return scheme == "https" || scheme == "http" || scheme == "wss" || scheme == "ws"
	case strings.HasSuffix(s, ":") && !strings.Contains(s, "/"):
		return schemeAllows(strings.TrimSuffix(s, ":"), scheme)
	}
	address, ok := pastScheme(s, scheme)
	return ok && hostMatches(address, host)
}

func schemeAllows(want, scheme string) bool {
	switch want {
	case scheme:
		return true
	case "http":
		return scheme == "https"
	case "https", "ws":
		return scheme == "wss"
	}
	return false
}

func pastScheme(s, scheme string) (string, bool) {
	if i := strings.Index(s, "://"); i >= 0 {
		return s[i+3:], schemeAllows(s[:i], scheme)
	}
	return s, scheme == "https" || scheme == "wss"
}

func hostMatches(address, host string) bool {
	authority, _, _ := strings.Cut(address, "/")
	named := beforePort(authority)
	if rest, ok := strings.CutPrefix(named, "*."); ok {
		return strings.HasSuffix(host, "."+rest)
	}
	return named == host
}

func beforePort(authority string) string {
	if i := strings.LastIndex(authority, ":"); i >= 0 {
		return authority[:i]
	}
	return authority
}

var cspText = regexp.MustCompile("[\"'`]([^\"'`]*(?:default-src|script-src|connect-src|img-src)[^\"'`]*)[\"'`]")

func policyIn(content []byte) (string, int) {
	lower := bytes.ToLower(content)
	enforced := bytes.Count(lower, []byte("content-security-policy"))
	if enforced == 0 || bytes.Count(lower, []byte("content-security-policy-report-only")) == enforced {
		return "", 0
	}
	found := slices.Concat(lo.Map(bytes.Split(content, []byte("\n")), func(line []byte, i int) []policyPart { return policyParts(line, i+1) })...)
	if len(found) == 0 {
		return "", 0
	}
	return strings.Join(lo.Map(found, func(p policyPart, _ int) string { return p.text }), ";"), found[0].line
}

type policyPart struct {
	text string
	line int
}

func policyParts(line []byte, number int) []policyPart {
	return lo.Map(cspText.FindAllSubmatch(line, -1), func(m [][]byte, _ int) policyPart {
		return policyPart{text: string(m[1]), line: number}
	})
}

var cspFiles = map[string]bool{
	".html": true, ".htm": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true,
	".cjs": true, ".astro": true, ".vue": true, ".svelte": true, ".py": true, ".go": true, ".json": true,
}

func blocked(p policy, used []tracker) []string {
	return slices.Concat(lo.Map(used, func(t tracker, _ int) []string { return blockedFor(p, t) })...)
}

func blockedFor(p policy, t tracker) []string {
	lacking := over.Keep(t.Needs, func(n cspNeed) bool { return !p.allows(n.Directive, cmp.Or(n.Scheme, "https"), n.Host) })
	if len(lacking) == 0 {
		return nil
	}
	order := lo.Uniq(lo.Map(lacking, func(n cspNeed, _ int) string { return n.Directive }))
	parts := lo.Map(order, func(d string, _ int) string { return strings.Join(sourcesFor(lacking, d), " ") + " to " + d })
	return []string{t.Name + " needs " + strings.Join(parts, ", ")}
}

func sourcesFor(needs []cspNeed, directive string) []string {
	return lo.Uniq(lo.FilterMap(needs, func(n cspNeed, _ int) (string, bool) { return n.Source, n.Directive == directive }))
}

func trackersIn(files []File) []tracker {
	return over.Keep(trackers, func(t tracker) bool {
		return slices.ContainsFunc(files, func(f File) bool { return mayLoad(f) && containsAny(f.Content, t.Signs) })
	})
}

func mayLoad(f File) bool {
	return f.Content != nil && cspFiles[strings.ToLower(path.Ext(f.Path))] && !stack.IsVendored(f.Path) && !stack.IsTest(f.Path)
}

func containsAny(b []byte, signs []string) bool {
	return slices.ContainsFunc(signs, func(s string) bool { return bytes.Contains(b, []byte(s)) })
}

func w178(r Repo, _ Context) outcome {
	used := trackersIn(r.Files)
	if len(used) == 0 {
		return outcome{}
	}
	served := lo.Map(over.Keep(r.Files, mayLoad), func(f File, _ int) outcome {
		text, line := policyIn(f.Content)
		if text == "" {
			return outcome{}
		}
		return blocksAnalytics(f.Path, line, text, used)
	})
	return gathered(slices.Concat(manifestPolicies(r, used), served))
}

func manifestPolicies(r Repo, used []tracker) []outcome {
	if !r.HasManifest {
		return nil
	}
	named := over.Keep(slices.Sorted(maps.Keys(r.Manifest.Routes.Headers)), func(k string) bool { return strings.EqualFold(k, "Content-Security-Policy") })
	return lo.Map(named, func(k string, _ int) outcome {
		return blocksAnalytics(manifestFile, yamlLine(r.ManifestNode, "/routes/headers"), r.Manifest.Routes.Headers[k], used)
	})
}

func blocksAnalytics(file string, line int, text string, used []tracker) outcome {
	lacks := blocked(parsePolicy(text), used)
	if len(lacks) == 0 {
		return outcome{}
	}
	return one("W178", file, line, fmt.Sprintf("The Content-Security-Policy in %s blocks the app's analytics, which then records no visits: %s.", file, strings.Join(lacks, "; ")))
}
