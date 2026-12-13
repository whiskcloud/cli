package supply

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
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
		Packages map[string]struct {
			Name      string `json:"name"`
			Version   string `json:"version"`
			Resolved  string `json:"resolved"`
			Integrity string `json:"integrity"`
			Link      bool   `json:"link"`
			InBundle  bool   `json:"inBundle"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("%s is not JSON: %w", file, err)
	}
	out := []Package{}
	for _, key := range slices.Sorted(maps.Keys(lock.Packages)) {
		e := lock.Packages[key]
		i := strings.LastIndex(key, "node_modules/")
		if i < 0 || e.Link || e.InBundle {
			continue
		}
		name := e.Name
		if name == "" {
			name = key[i+len("node_modules/"):]
		}
		p := Package{Ecosystem: NPM, Name: name, Version: e.Version, Lockfile: file}
		if !strings.HasPrefix(e.Resolved, npmRegistry) {
			p.Source = e.Resolved
			if p.Source == "" {
				p.Source = "(no address)"
			}
		}
		p.NoHash = e.Integrity == ""
		out = append(out, p)
	}
	return Unique(out), nil
}

func ParseGoSum(file string, b []byte) []Package {
	out := []Package{}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 3 || strings.HasSuffix(f[1], "/go.mod") {
			continue
		}
		out = append(out, Package{Ecosystem: Go, Name: f[0], Version: f[1], Lockfile: file})
	}
	return Unique(out)
}

func ParseUV(file string, b []byte) []Package {
	out := []Package{}
	var cur *Package
	own := false
	flush := func() {
		if cur != nil && cur.Name != "" && !own {
			out = append(out, *cur)
		}
		cur, own = nil, false
	}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			if line == "[[package]]" {
				flush()
				cur = &Package{Ecosystem: PyPI, Lockfile: file}
				continue
			}
			if cur != nil && !strings.HasPrefix(line, "[package.") {
				flush()
			}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "name":
			cur.Name = strings.Trim(v, `"`)
		case "version":
			cur.Version = strings.Trim(v, `"`)
		case "source":
			kind, addr := uvSource(v)
			switch kind {
			case "registry":
				if addr != "https://pypi.org/simple" {
					cur.Source = addr
				}
			case "virtual", "editable", "directory":
				own = true
			default:
				cur.Source = kind + " " + addr
			}
		}
	}
	flush()
	return Unique(out)
}

const cratesRegistry = "registry+https://github.com/rust-lang/crates.io-index"

func ParseCargo(file string, b []byte) []Package {
	blocks := strings.Split(string(b), "[[package]]")
	field := func(block, name string) (string, bool) {
		for line := range strings.SplitSeq(block, "\n") {
			k, v, ok := strings.Cut(line, "=")
			if ok && strings.TrimSpace(k) == name {
				return strings.Trim(strings.TrimSpace(v), `"`), true
			}
		}
		return "", false
	}
	out := []Package{}
	for _, block := range blocks[1:] {
		source, fromSomewhere := field(block, "source")
		if !fromSomewhere {
			continue
		}
		name, _ := field(block, "name")
		version, _ := field(block, "version")
		_, hashed := field(block, "checksum")
		p := Package{Ecosystem: Crate, Name: name, Version: version, Lockfile: file, NoHash: !hashed}
		if source != cratesRegistry {
			p.Source = source
		}
		out = append(out, p)
	}
	return Unique(out)
}

func uvSource(v string) (kind, addr string) {
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(v, "{"), "}"))
	k, a, _ := strings.Cut(v, "=")
	a = strings.TrimSpace(a)
	if i := strings.Index(a, `"`); i == 0 {
		if j := strings.Index(a[1:], `"`); j >= 0 {
			a = a[1 : j+1]
		}
	}
	return strings.TrimSpace(k), a
}

func Unique(ps []Package) []Package {
	seen := map[Package]bool{}
	out := make([]Package, 0, len(ps))
	for _, p := range ps {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Ecosystem != b.Ecosystem {
			return a.Ecosystem < b.Ecosystem
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return a.Lockfile < b.Lockfile
	})
	return out
}

func Added(before, after []Package) []Package {
	had := map[string]bool{}
	for _, p := range before {
		had[p.Ecosystem+" "+p.Key()] = true
	}
	out := []Package{}
	seen := map[string]bool{}
	for _, p := range Unique(after) {
		k := p.Ecosystem + " " + p.Key()
		if had[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	return out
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
	out := []Package{}
	for _, p := range added {
		if p.Source == "" && !p.NoHash && allow[p.Key()] == "" {
			out = append(out, p)
		}
	}
	return out
}

func Decide(added []Package, ages map[string]Age, allow map[string]string, now time.Time, asked int) []Problem {
	days := waitDays(asked)
	wait := time.Duration(days) * 24 * time.Hour
	out := []Problem{}
	for _, p := range added {
		switch {
		case p.Source != "":
			out = append(out, Problem{Code: CodeSource, Package: p, Reason: "fetched from " + p.Source + " instead of the registry"})
			continue
		case p.NoHash:
			out = append(out, Problem{Code: CodeNoHash, Package: p, Reason: "the lockfile has no integrity hash for it"})
			continue
		case allow[p.Key()] != "":
			continue
		}
		a, ok := ages[AgeKey(p)]
		switch {
		case !ok || a.Published.IsZero():
			why := a.Err
			if why == "" {
				why = "the registry did not say when it was published"
			}
			out = append(out, Problem{Code: CodeAgeUnknown, Package: p, Reason: why})
		case now.Sub(a.Published) < wait:
			out = append(out, Problem{Code: CodeTooNew, Package: p, Published: a.Published, Ready: a.Published.Add(wait),
				Reason: fmt.Sprintf("published %s, under %d days ago", a.Published.UTC().Format(time.RFC3339), days),
				Settle: SettleOn(p.Version, a.Releases, now.Add(-wait))})
		}
	}
	return out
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
	top := problems[0]
	for _, p := range problems[1:] {
		if rank[p.Code] < rank[top.Code] {
			top = p
		}
	}
	return top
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
