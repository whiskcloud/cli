package redirects

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
)

type Rule struct {
	From   string `json:"from"`
	To     string `json:"to,omitempty"`
	Status int    `json:"status,omitempty"`
	Query  string `json:"query,omitempty"`
}

const (
	MaxRules     = 10_000
	MaxLength    = 2_000
	MaxParams    = 10
	MaxPatterns  = 1_000
	MaxFileBytes = 2 << 20
	maxHops      = 20
)

const (
	QueryKeep = "keep"
	QueryDrop = "drop"
)

const DefaultStatus = 301

type Problem struct {
	Index   int    `json:"index"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (p Problem) String() string {
	return fmt.Sprintf("redirect %d %s: %s", p.Index, p.Field, p.Message)
}

func (r Rule) Normal() Rule {
	return Rule{From: r.From, To: r.To, Status: cmp.Or(r.Status, DefaultStatus), Query: cmp.Or(r.Query, defaultQuery(r.From))}
}

func defaultQuery(from string) string {
	if strings.Contains(from, "?") {
		return QueryDrop
	}
	return QueryKeep
}

func (r Rule) Prefix() bool { return strings.HasSuffix(r.From, "/*") }

func (r Rule) Pattern() bool { return len(names(r.From)) > 0 }

var reName = regexp.MustCompile(`^:[A-Za-z_][A-Za-z0-9_]*$`)
var reToName = regexp.MustCompile(`:[A-Za-z_][A-Za-z0-9_]*`)

func names(from string) []string {
	path, _, _ := strings.Cut(from, "?")
	return over.Map(over.Keep(strings.Split(path, "/"), reName.MatchString), func(seg string) string { return seg[1:] })
}

type reading struct {
	query    url.Values
	queryErr error
	to       *url.URL
	toErr    error
	toQuery  url.Values
}

func queryOf(target string) string {
	_, query, _ := strings.Cut(target, "?")
	return query
}

func absolute(to string) string { return strings.ReplaceAll(to, "*", "x") }

func checked(rules []Rule, read []reading) []Problem {
	if len(rules) > MaxRules {
		return []Problem{{Index: MaxRules, Field: "from", Message: fmt.Sprintf("%d redirects; an app may have at most %d. Replace runs of rules with a prefix rule (/old/* to /new/*)", len(rules), MaxRules)}}
	}
	if patterns := len(over.Keep(rules, Rule.Pattern)); patterns > MaxPatterns {
		return []Problem{{Index: MaxRules, Field: "from", Message: fmt.Sprintf("%d rules with :name segments; at most %d. Use a prefix rule (/old/* to /new/*) where the rest of the path is kept", patterns, MaxPatterns)}}
	}
	if out := ruleProblems(rules, read); len(out) > 0 {
		return out
	}
	return loops(compiled(rules, read), read)
}

type keyed struct {
	problems []Problem
	key      string
}

func ruleProblems(rules []Rule, read []reading) []Problem {
	each := over.MapAt(rules, func(i int, r Rule) keyed {
		if ps := checkOne(r, read[i]); len(ps) > 0 {
			return keyed{problems: over.Map(ps, func(p Problem) Problem { return Problem{Index: i, Field: p.Field, Message: p.Message} })}
		}
		return keyed{key: matchKey(r, read[i].query)}
	})
	first := firstIndex(each, func(k keyed) string { return k.key })
	return slices.Concat(over.MapAt(each, func(i int, k keyed) []Problem {
		if len(k.problems) > 0 || first[k.key] == i {
			return k.problems
		}
		return []Problem{{Index: i, Field: "from", Message: fmt.Sprintf("%s is already redirected by redirect %d", rules[i].From, first[k.key])}}
	})...)
}

func firstIndex[T any, K comparable](xs []T, key func(T) K) map[K]int {
	return maps.Collect(func(yield func(K, int) bool) {
		for i, x := range slices.Backward(xs) {
			if !yield(key(x), i) {
				return
			}
		}
	})
}

func loops(m *Matcher, read []reading) []Problem {
	return slices.Concat(over.MapAt(m.rules, func(i int, _ Rule) []Problem {
		if hops, loop := m.follow(i, read); loop {
			return []Problem{{Index: i, Field: "to", Message: "redirects in a loop: " + strings.Join(hops, " to ")}}
		}
		return nil
	})...)
}

func checkOne(r Rule, read reading) []Problem {
	n := r.Normal()
	return slices.Concat(fromProblems(n.From, read), statusProblems(n, read), queryProblems(n.Query))
}

func problem(field, msg string) []Problem { return []Problem{{Field: field, Message: msg}} }

func problemIf(bad bool, field, msg string) []Problem {
	if bad {
		return problem(field, msg)
	}
	return nil
}

func fromProblems(from string, read reading) []Problem {
	switch {
	case from == "":
		return problem("from", "required: the old path, such as /about-us")
	case len(from) > MaxLength:
		return problem("from", fmt.Sprintf("longer than %d characters", MaxLength))
	case !strings.HasPrefix(from, "/") || strings.HasPrefix(from, "//"):
		return problem("from", from+" is not a path; write it from the first slash, such as /about-us")
	case strings.ContainsAny(from, "# \t\r\n"):
		return problem("from", from+" has a space or #; percent-encode it")
	}
	path, query, hasQuery := strings.Cut(from, "?")
	star := strings.Index(path, "*")
	_, escape := url.PathUnescape(path)
	return slices.Concat(
		problemIf(star >= 0 && (star != len(path)-1 || !strings.HasSuffix(path, "/*")), "from", "* may only end the path, after a slash, such as /blog/*"),
		problemIf(escape != nil, "from", from+" has a broken percent-encoding"),
		problemIf(under(path, "/.whisk") || under(path, "/.well-known/acme-challenge"), "from", path+" is the platform's own; it cannot be redirected"),
		nameProblems(path, hasQuery),
		ruleQueryProblems(path, query, hasQuery, read),
	)
}

func nameProblems(path string, hasQuery bool) []Problem {
	ns := names(path)
	if len(ns) == 0 {
		return nil
	}
	first := firstIndex(ns, func(n string) string { return n })
	repeated := over.KeepAt(ns, func(i int, n string) bool { return first[n] != i })
	return slices.Concat(
		slices.Concat(over.Map(repeated, func(n string) []Problem {
			return problem("from", ":"+n+" appears twice; give each segment its own name")
		})...),
		problemIf(strings.HasSuffix(path, "*") || hasQuery, "from", "a rule with :name segments cannot also end in /* or name a query"),
	)
}

func ruleQueryProblems(path, query string, hasQuery bool, read reading) []Problem {
	switch {
	case !hasQuery:
		return nil
	case strings.HasSuffix(path, "*"):
		return problem("from", "a prefix rule cannot name a query")
	case read.queryErr != nil || query == "":
		return problem("from", "the query "+query+" does not parse; write it as ?name=value&other=value")
	case len(read.query) > MaxParams:
		return problem("from", fmt.Sprintf("names %d query parameters; at most %d", len(read.query), MaxParams))
	}
	return nil
}

func statusProblems(r Rule, read reading) []Problem {
	switch r.Status {
	case 301, 302, 307, 308:
		return checkTo(r, read)
	case 410:
		return problemIf(r.To != "", "to", "a 410 answers that the page is gone for good; remove to")
	}
	return problem("status", strconv.Itoa(r.Status)+" is not a redirect status; use 301, 302, 307, 308 or 410")
}

func queryProblems(query string) []Problem {
	return problemIf(query != QueryKeep && query != QueryDrop, "query", query+" is not keep or drop")
}

func checkTo(r Rule, read reading) []Problem {
	to := r.To
	switch {
	case to == "":
		return problem("to", "required: the new path or URL, such as /about")
	case len(to) > MaxLength:
		return problem("to", fmt.Sprintf("longer than %d characters", MaxLength))
	case strings.ContainsAny(to, " \t\r\n"):
		return problem("to", to+" has a space; percent-encode it")
	}
	return slices.Concat(starProblems(r), addressProblems(to, read))
}

func starProblems(r Rule) []Problem {
	switch {
	case !strings.Contains(r.To, "*"):
		return nil
	case !r.Prefix():
		return problem("to", "* in to takes the rest of the path, so from must end in /* too")
	}
	return problemIf(strings.Count(r.To, "*") > 1 || !strings.HasSuffix(strings.SplitN(r.To, "?", 2)[0], "*"), "to", "* may only end the path in to, such as /news/*")
}

func addressProblems(to string, read reading) []Problem {
	if strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "//") {
		return nil
	}
	u := read.to
	return problemIf(read.toErr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil, "to", to+" is neither a path (/new) nor an http or https address")
}

func under(path, dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }

func matchKey(r Rule, query url.Values) string {
	path, raw, _ := strings.Cut(r.From, "?")
	cleaned := clean(shapeOf(r, path))
	if raw == "" {
		return cleaned
	}
	return cleaned + "?" + query.Encode()
}

func shapeOf(r Rule, path string) string {
	if !r.Pattern() {
		return path
	}
	return strings.Join(over.Map(strings.Split(path, "/"), func(seg string) string {
		if reName.MatchString(seg) {
			return ":"
		}
		return seg
	}), "/")
}

func clean(p string) string { return trimSlash(unescaped(p)) }

func unescaped(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}

func trimSlash(p string) string {
	if len(p) > 1 {
		return strings.TrimSuffix(p, "/")
	}
	return p
}

type Matcher struct {
	rules    []Rule
	exact    map[string][]int
	params   []url.Values
	prefix   map[string]int
	patterns map[int][]pattern
}

type pattern struct {
	rule     int
	segs     []string
	names    []string
	literals int
}

func compiled(rules []Rule, read []reading) *Matcher {
	normal := over.Map(rules, Rule.Normal)
	valid := over.Keep(indexes(len(normal)), func(i int) bool { return len(checkOne(normal[i], read[i])) == 0 })
	exact := over.Keep(valid, func(i int) bool { return !normal[i].Pattern() && !normal[i].Prefix() })
	prefixes := over.Keep(valid, func(i int) bool { return !normal[i].Pattern() && normal[i].Prefix() })
	named := over.Keep(valid, func(i int) bool { return normal[i].Pattern() })
	exactParams := over.Table(exact, func(i int) (int, url.Values) {
		if queryOf(normal[i].From) == "" {
			return i, nil
		}
		return i, read[i].query
	})
	patterns := over.Map(named, func(i int) pattern { return patternOf(i, normal[i].From) })
	return &Matcher{
		rules:    normal,
		exact:    exactRules(exact, normal, exactParams),
		params:   over.Map(indexes(len(normal)), func(i int) url.Values { return exactParams[i] }),
		prefix:   prefixRules(prefixes, normal),
		patterns: patternsByLength(patterns),
	}
}

func indexes(n int) []int {
	return over.MapAt(make([]struct{}, n), func(i int, _ struct{}) int { return i })
}

func pathOf(from string) string {
	path, _, _ := strings.Cut(from, "?")
	return path
}

func patternOf(rule int, from string) pattern {
	segs := segments(clean(pathOf(from)))
	named := over.Map(segs, func(seg string) string {
		if reName.MatchString(seg) {
			return seg[1:]
		}
		return ""
	})
	return pattern{rule: rule, segs: segs, names: named, literals: len(over.Keep(named, func(n string) bool { return n == "" }))}
}

func exactKey(r Rule) string { return clean(pathOf(r.From)) }

func prefixKey(r Rule) string { return clean(strings.TrimSuffix(pathOf(r.From), "*")) }

func exactRules(exact []int, rules []Rule, params map[int]url.Values) map[string][]int {
	sorted := slices.SortedStableFunc(slices.Values(exact), func(a, b int) int {
		return cmp.Or(cmp.Compare(exactKey(rules[a]), exactKey(rules[b])), cmp.Compare(len(params[b]), len(params[a])))
	})
	return runs(sorted, func(i int) string { return exactKey(rules[i]) })
}

func prefixRules(prefixes []int, rules []Rule) map[string]int {
	first := firstIndex(prefixes, func(i int) string { return prefixKey(rules[i]) })
	return over.Table(prefixes, func(i int) (string, int) { return prefixKey(rules[i]), prefixes[first[prefixKey(rules[i])]] })
}

func patternsByLength(patterns []pattern) map[int][]pattern {
	sorted := slices.SortedStableFunc(slices.Values(patterns), func(a, b pattern) int {
		return cmp.Or(cmp.Compare(len(a.segs), len(b.segs)), cmp.Compare(b.literals, a.literals))
	})
	return runs(sorted, func(p pattern) int { return len(p.segs) })
}

func endOfRun(starts []int, n, last int) int {
	if n+1 < len(starts) {
		return starts[n+1]
	}
	return last
}

func runs[T any, K comparable](sorted []T, key func(T) K) map[K][]T {
	starts := over.Keep(indexes(len(sorted)), func(i int) bool { return i == 0 || key(sorted[i]) != key(sorted[i-1]) })
	return over.Table(indexes(len(starts)), func(n int) (K, []T) {
		return key(sorted[starts[n]]), sorted[starts[n]:endOfRun(starts, n, len(sorted))]
	})
}

func segments(p string) []string {
	rest := strings.TrimPrefix(p, "/")
	if rest == "" {
		return nil
	}
	return strings.Split(rest, "/")
}

type hit struct {
	rule int
	rest string
	vars map[string]string
}

func (m *Matcher) Len() int { return len(m.rules) }

type Answer struct {
	Rule     int
	Status   int
	Location string
}

func (m *Matcher) wantsQuery(path string) bool {
	list := m.exact[clean(path)]
	return len(list) > 0 && len(m.params[list[0]]) > 0
}

func (m *Matcher) answer(path, rawQuery, base string, query url.Values) (Answer, bool) {
	h, ok := m.find(path, query)
	if !ok {
		return Answer{}, false
	}
	r := m.rules[h.rule]
	if r.Status == 410 {
		return Answer{Rule: h.rule, Status: 410}, true
	}
	return Answer{Rule: h.rule, Status: r.Status, Location: location(r, h, rawQuery, base)}, true
}

func (m *Matcher) find(path string, query url.Values) (hit, bool) {
	p := clean(path)
	for _, i := range m.exact[p] {
		if carries(query, m.params[i]) {
			return hit{rule: i}, true
		}
	}
	if h, ok := m.patternHit(p); ok {
		return h, true
	}
	return m.prefixHit(p, path)
}

func (m *Matcher) patternHit(p string) (hit, bool) {
	if len(m.patterns) == 0 {
		return hit{}, false
	}
	segs := segments(p)
	for _, pt := range m.patterns[len(segs)] {
		if vars, ok := pt.match(segs); ok {
			return hit{rule: pt.rule, vars: vars}, true
		}
	}
	return hit{}, false
}

func (m *Matcher) prefixHit(p, path string) (hit, bool) {
	key := over.While(p, func(key string) bool {
		_, ok := m.prefix[key]
		return !ok && key != "/"
	}, parent)
	i, ok := m.prefix[key]
	if !ok {
		return hit{}, false
	}
	return hit{rule: i, rest: restAfter(p, key, path)}, true
}

func parent(key string) string {
	cut := strings.LastIndex(key, "/")
	if cut <= 0 {
		return "/"
	}
	return key[:cut]
}

func restAfter(p, key, path string) string {
	rest := strings.TrimPrefix(strings.TrimPrefix(p, key), "/")
	if strings.HasSuffix(path, "/") && rest != "" {
		return rest + "/"
	}
	return rest
}

func (pt pattern) match(segs []string) (map[string]string, bool) {
	for j, seg := range segs {
		if pt.names[j] == "" && seg != pt.segs[j] || seg == "" {
			return nil, false
		}
	}
	return maps.Collect(func(yield func(string, string) bool) {
		for j, n := range pt.names {
			if n != "" && !yield(n, segs[j]) {
				return
			}
		}
	}), true
}

func carries(q, want url.Values) bool {
	for k, vs := range want {
		for _, v := range vs {
			if !slices.Contains(q[k], v) {
				return false
			}
		}
	}
	return true
}

func location(r Rule, h hit, rawQuery, base string) string {
	to := strings.Replace(r.To, "*", (&url.URL{Path: h.rest}).EscapedPath(), 1)
	return based(queried(filled(to, h.vars), r.Query, rawQuery), base)
}

func filled(to string, vars map[string]string) string {
	if len(vars) == 0 {
		return to
	}
	return fill(to, func(n string) (string, bool) {
		v, ok := vars[n]
		return url.PathEscape(v), ok
	})
}

func queried(to, keep, rawQuery string) string {
	switch {
	case keep != QueryKeep || rawQuery == "":
		return to
	case strings.Contains(to, "?"):
		return to + "&" + rawQuery
	}
	return to + "?" + rawQuery
}

func based(to, base string) string {
	if base != "" && strings.HasPrefix(to, "/") {
		return strings.TrimSuffix(base, "/") + to
	}
	return to
}

func (m *Matcher) follow(i int, read []reading) ([]string, bool) {
	return m.hop(i, []string{m.rules[i].From}, []int{i}, maxHops, read)
}

func (m *Matcher) hop(cur int, hops []string, visited []int, left int, read []reading) ([]string, bool) {
	if left == 0 {
		return hops, true
	}
	r := m.rules[cur]
	if r.Status == 410 || !strings.HasPrefix(r.To, "/") {
		return hops, false
	}
	target := sample(r)
	longer := slices.Concat(hops, []string{target})
	h, ok := m.find(pathOf(target), read[cur].toQuery)
	switch {
	case !ok:
		return longer, false
	case slices.Contains(visited, h.rule):
		return longer, true
	}
	return m.hop(h.rule, longer, slices.Concat(visited, []int{h.rule}), left-1, read)
}

func sample(r Rule) string {
	to := strings.Replace(r.To, "*", "whisk-sample", 1)
	defined := names(r.From)
	return fill(to, func(n string) (string, bool) { return "whisk-sample", slices.Contains(defined, n) })
}

func fill(to string, value func(string) (string, bool)) string {
	path, rest, hasRest := strings.Cut(to, "?")
	scheme, after := cutScheme(path)
	replaced := scheme + reToName.ReplaceAllStringFunc(after, func(tok string) string {
		if v, ok := value(tok[1:]); ok {
			return v
		}
		return tok
	})
	if hasRest {
		return replaced + "?" + rest
	}
	return replaced
}

func cutScheme(path string) (string, string) {
	if i := strings.Index(path, "://"); i >= 0 {
		return path[:i+3], path[i+3:]
	}
	return "", path
}

type Chain struct {
	Index int      `json:"index"`
	Hops  []string `json:"hops"`
}

func chains(m *Matcher, read []reading) []Chain {
	return slices.Concat(over.MapAt(m.rules, func(i int, _ Rule) []Chain {
		if hops, loop := m.follow(i, read); !loop && len(hops) > 2 {
			return []Chain{{Index: i, Hops: hops}}
		}
		return nil
	})...)
}

func ForMethod(status int, method string) int {
	if method == "GET" || method == "HEAD" {
		return status
	}
	switch status {
	case 301:
		return 308
	case 302:
		return 307
	}
	return status
}

func readRule(r Rule) reading {
	query, queryErr := url.ParseQuery(queryOf(r.From))
	to, toErr := url.Parse(absolute(r.To))
	toQuery, _ := url.ParseQuery(queryOf(sample(r)))
	return reading{query: query, queryErr: queryErr, to: to, toErr: toErr, toQuery: toQuery}
}

func Check(rules []Rule) []Problem {
	return checked(rules, over.Map(rules[:min(len(rules), MaxRules)], readRule))
}

func Compile(rules []Rule) *Matcher { return compiled(rules, over.Map(rules, readRule)) }

func Chains(rules []Rule) []Chain {
	read := over.Map(rules, readRule)
	return chains(compiled(rules, read), read)
}

func (m *Matcher) Match(path, rawQuery, base string) (Answer, bool) {
	wants := m.wantsQuery(path)
	if wants {
		query, _ := url.ParseQuery(rawQuery)
		return m.answer(path, rawQuery, base, query)
	}
	return m.answer(path, rawQuery, base, nil)
}
