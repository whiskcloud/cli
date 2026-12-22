package supply

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
)

const (
	NPM   = "npm"
	Go    = "Go"
	PyPI  = "PyPI"
	Crate = "crates.io"
)

const DefaultDays = 7

const AllowDir = ".whisk/new-packages"

const (
	CodeTooNew     = "PACKAGE_TOO_NEW"
	CodeSource     = "PACKAGE_SOURCE_UNTRUSTED"
	CodeNoHash     = "PACKAGE_UNVERIFIED"
	CodeAgeUnknown = "PACKAGE_AGE_UNKNOWN"
)

type Package struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Source    string `json:"source,omitempty"`
	NoHash    bool   `json:"no_hash,omitempty"`
	Lockfile  string `json:"lockfile"`
}

func (p Package) Key() string { return p.Name + "@" + p.Version }

func IsLockfile(p string) bool {
	switch path.Base(p) {
	case "package-lock.json", "go.sum", "go.work.sum", "uv.lock", "Cargo.lock":
		return true
	}
	return false
}

func Parse(file string, b []byte) ([]Package, error) {
	switch path.Base(file) {
	case "package-lock.json":
		return ParseNPM(file, b)
	case "go.sum", "go.work.sum":
		return ParseGoSum(file, b), nil
	case "uv.lock":
		return ParseUV(file, b), nil
	case "Cargo.lock":
		return ParseCargo(file, b), nil
	}
	return nil, fmt.Errorf("%s is not a lockfile the check reads", file)
}

const npmRegistry = "https://registry.npmjs.org/"

func ParseNPM(file string, b []byte) ([]Package, error) {
	var lock struct {
		Packages map[string]npmEntry `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("%s is not JSON: %w", file, err)
	}
	return Unique(over.Flat(slices.Sorted(maps.Keys(lock.Packages)), func(key string) []Package {
		return npmPackage(file, key, lock.Packages[key])
	})), nil
}

type npmEntry struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Resolved  string `json:"resolved"`
	Integrity string `json:"integrity"`
	Link      bool   `json:"link"`
	InBundle  bool   `json:"inBundle"`
}

func npmPackage(file, key string, e npmEntry) []Package {
	i := strings.LastIndex(key, "node_modules/")
	if i < 0 || e.Link || e.InBundle {
		return nil
	}
	name := cmp.Or(e.Name, key[i+len("node_modules/"):])
	return []Package{{Ecosystem: NPM, Name: name, Version: e.Version, Source: npmSource(e.Resolved), NoHash: e.Integrity == "", Lockfile: file}}
}

func npmSource(resolved string) string {
	if strings.HasPrefix(resolved, npmRegistry) {
		return ""
	}
	return cmp.Or(resolved, "(no address)")
}

func ParseGoSum(file string, b []byte) []Package {
	return Unique(over.Flat(scannedLines(string(b), bufio.MaxScanTokenSize), func(line string) []Package {
		f := strings.Fields(line)
		if len(f) != 3 || strings.HasSuffix(f[1], "/go.mod") {
			return nil
		}
		return []Package{{Ecosystem: Go, Name: f[0], Version: f[1], Lockfile: file}}
	}))
}

const uvLineLimit = 4 * 1024 * 1024

type uvState struct {
	current Package
	open    bool
	own     bool
	done    []Package
}

func ParseUV(file string, b []byte) []Package {
	states := over.Scan(scannedLines(string(b), uvLineLimit), uvState{}, func(_ int, s uvState, line string) uvState {
		return s.read(file, strings.TrimSpace(line))
	})
	closed := over.Flat(states, func(s uvState) []Package { return s.done })
	return Unique(slices.Concat(closed, states[len(states)-1].finished()))
}

func (s uvState) finished() []Package {
	if s.open && s.current.Name != "" && !s.own {
		return []Package{s.current}
	}
	return nil
}

func (s uvState) kept() uvState {
	return uvState{current: s.current, open: s.open, own: s.own}
}

func (s uvState) read(file, line string) uvState {
	switch {
	case line == "[[package]]":
		return uvState{current: Package{Ecosystem: PyPI, Lockfile: file}, open: true, done: s.finished()}
	case strings.HasPrefix(line, "[") && s.open && !strings.HasPrefix(line, "[package."):
		return uvState{done: s.finished()}
	case strings.HasPrefix(line, "[") || !s.open:
		return s.kept()
	}
	k, v, ok := strings.Cut(line, "=")
	if !ok {
		return s.kept()
	}
	return s.field(strings.TrimSpace(k), strings.TrimSpace(v))
}

func (s uvState) field(k, v string) uvState {
	switch k {
	case "name":
		return s.holding(Package{Ecosystem: s.current.Ecosystem, Name: strings.Trim(v, `"`), Version: s.current.Version, Source: s.current.Source, Lockfile: s.current.Lockfile})
	case "version":
		return s.holding(Package{Ecosystem: s.current.Ecosystem, Name: s.current.Name, Version: strings.Trim(v, `"`), Source: s.current.Source, Lockfile: s.current.Lockfile})
	case "source":
		return s.sourced(v)
	}
	return s.kept()
}

func (s uvState) holding(p Package) uvState {
	return uvState{current: p, open: s.open, own: s.own}
}

func (s uvState) sourced(v string) uvState {
	kind, addr := uvSource(v)
	switch kind {
	case "registry":
		if addr == "https://pypi.org/simple" {
			return s.kept()
		}
		return s.from(addr)
	case "virtual", "editable", "directory":
		return uvState{current: s.current, open: s.open, own: true}
	}
	return s.from(kind + " " + addr)
}

func (s uvState) from(source string) uvState {
	return s.holding(Package{Ecosystem: s.current.Ecosystem, Name: s.current.Name, Version: s.current.Version, Source: source, Lockfile: s.current.Lockfile})
}

const cratesRegistry = "registry+https://github.com/rust-lang/crates.io-index"

func ParseCargo(file string, b []byte) []Package {
	blocks := strings.Split(string(b), "[[package]]")
	return Unique(over.Flat(blocks[1:], func(block string) []Package { return cargoPackage(file, block) }))
}

func cargoField(block, name string) (string, bool) {
	for line := range strings.SplitSeq(block, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == name {
			return strings.Trim(strings.TrimSpace(v), `"`), true
		}
	}
	return "", false
}

func cargoPackage(file, block string) []Package {
	source, fromSomewhere := cargoField(block, "source")
	if !fromSomewhere {
		return nil
	}
	name, _ := cargoField(block, "name")
	version, _ := cargoField(block, "version")
	_, hashed := cargoField(block, "checksum")
	return []Package{{Ecosystem: Crate, Name: name, Version: version, Source: otherSource(source), Lockfile: file, NoHash: !hashed}}
}

func otherSource(source string) string {
	if source == cratesRegistry {
		return ""
	}
	return source
}

func uvSource(v string) (kind, addr string) {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(v, "{"), "}"))
	k, a, _ := strings.Cut(inner, "=")
	return strings.TrimSpace(k), leadingQuoted(strings.TrimSpace(a))
}

func leadingQuoted(a string) string {
	if rest, ok := strings.CutPrefix(a, `"`); ok {
		if quoted, _, closed := strings.Cut(rest, `"`); closed {
			return quoted
		}
	}
	return a
}

func Unique(ps []Package) []Package {
	sorted := slices.SortedFunc(slices.Values(over.Unique(ps)), comparePackages)
	return slices.AppendSeq(make([]Package, 0, len(ps)), slices.Values(sorted))
}

func comparePackages(a, b Package) int {
	return cmp.Or(cmp.Compare(a.Ecosystem, b.Ecosystem), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Version, b.Version), cmp.Compare(a.Lockfile, b.Lockfile))
}

func Added(before, after []Package) []Package {
	had := over.Set(over.Map(before, AgeKey))
	candidates := Unique(after)
	keys := over.Map(candidates, AgeKey)
	first := maps.Collect(func(yield func(string, int) bool) {
		for i, k := range slices.Backward(keys) {
			if !yield(k, i) {
				return
			}
		}
	})
	return orNone(over.KeepAt(candidates, func(i int, _ Package) bool { return !had[keys[i]] && first[keys[i]] == i }))
}

func orNone[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func Allowed(files map[string][]byte) map[string]string {
	return maps.Collect(func(yield func(string, string) bool) {
		for key, why := range vouchedEntries() {
			if !yield(key, why) {
				return
			}
		}
		for _, file := range slices.Sorted(maps.Keys(files)) {
			for line := range strings.Lines(string(files[file])) {
				if key, why, ok := allowLine(line); ok && !yield(key, why) {
					return
				}
			}
		}
	})
}

func allowLine(raw string) (key, why string, ok bool) {
	line := strings.TrimSpace(raw)
	f := strings.Fields(line)
	if strings.HasPrefix(line, "#") || len(f) < 2 || !strings.Contains(strings.TrimPrefix(f[0], "@"), "@") {
		return "", "", false
	}
	return f[0], strings.Join(f[1:], " "), true
}

type Problem struct {
	Code      string    `json:"code"`
	Package   Package   `json:"package"`
	Published time.Time `json:"published,omitzero"`
	Ready     time.Time `json:"ready,omitzero"`
	Reason    string    `json:"reason,omitempty"`
	Settle    string    `json:"settle,omitempty"`
}

type Age struct {
	Published time.Time
	Err       string
	Releases  []Release
}

func Needs(added []Package, allow map[string]string) []Package {
	return orNone(over.Keep(added, func(p Package) bool { return p.Source == "" && !p.NoHash && allow[p.Key()] == "" }))
}

func Decide(added []Package, ages map[string]Age, allow map[string]string, now time.Time, asked int) []Problem {
	days := waitDays(asked)
	return orNone(over.Flat(added, func(p Package) []Problem { return decideOne(p, ages, allow, now, days) }))
}

func decideOne(p Package, ages map[string]Age, allow map[string]string, now time.Time, days int) []Problem {
	wait := time.Duration(days) * 24 * time.Hour
	switch {
	case p.Source != "":
		return []Problem{{Code: CodeSource, Package: p, Reason: "fetched from " + p.Source + " instead of the registry"}}
	case p.NoHash:
		return []Problem{{Code: CodeNoHash, Package: p, Reason: "the lockfile has no integrity hash for it"}}
	case allow[p.Key()] != "":
		return nil
	}
	a, ok := ages[AgeKey(p)]
	switch {
	case !ok || a.Published.IsZero():
		return []Problem{{Code: CodeAgeUnknown, Package: p, Reason: cmp.Or(a.Err, "the registry did not say when it was published")}}
	case now.Sub(a.Published) < wait:
		return []Problem{{Code: CodeTooNew, Package: p, Published: a.Published, Ready: a.Published.Add(wait),
			Reason: fmt.Sprintf("published %s, under %d days ago", a.Published.UTC().Format(time.RFC3339), days),
			Settle: SettleOn(p.Version, a.Releases, now.Add(-wait))}}
	}
	return nil
}

var pseudo = regexp.MustCompile(`-(?:0\.)?(\d{14})-[0-9a-f]{12}(?:\.\d+)?$`)

func PseudoTime(version string) time.Time {
	m := pseudo.FindStringSubmatch(version)
	if m == nil {
		return time.Time{}
	}
	t, err := time.Parse("20060102150405", m[1])
	if err != nil {
		return time.Time{}
	}
	return t
}

func Worst(problems []Problem) Problem {
	rank := map[string]int{CodeSource: 0, CodeNoHash: 1, CodeTooNew: 2, CodeAgeUnknown: 3}
	return over.Fold(problems[1:], problems[0], func(top, p Problem) Problem {
		if rank[p.Code] < rank[top.Code] {
			return p
		}
		return top
	})
}

func AgeKey(p Package) string { return p.Ecosystem + " " + p.Key() }

func waitDays(days int) int {
	if days <= 0 {
		return DefaultDays
	}
	return days
}

func Message(problems []Problem, asked int) string {
	if len(problems) == 0 {
		return ""
	}
	days := waitDays(asked)
	lines := slices.Collect(func(yield func(string) bool) {
		for _, p := range problems {
			if !yield(problemLine(p)) {
				return
			}
		}
	})
	return strings.Join(lines, "") + fmt.Sprintf("Fix: run `whisk packages settle`, which moves each back to the newest version published at least %d days ago "+
		"that its dependents allow, and commit the lockfile (Go: go get MODULE@VERSION by hand). "+
		"Only when a newer version fixes a hole the code is open to and cannot wait, add a file under %s/ "+
		"with the line `NAME@VERSION why it cannot wait`; it lets that version past the wait alone.\n", days, AllowDir)
}

func problemLine(p Problem) string {
	return p.Code + ": " + p.Package.Ecosystem + " " + p.Package.Key() + " in " + p.Package.Lockfile + ": " + p.Reason + "." +
		settleNote(p.Settle) + readyNote(p.Ready) + "\n"
}

func settleNote(v string) string {
	if v == "" {
		return ""
	}
	return " " + v + " is old enough."
}

func readyNote(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return " It can land from " + t.UTC().Format(time.RFC3339) + "."
}
