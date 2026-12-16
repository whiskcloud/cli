package supply

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

const npmLock = `{
  "name": "app", "lockfileVersion": 3,
  "packages": {
    "": {"name": "app", "dependencies": {"left-pad": "^1.3.0"}},
    "node_modules/left-pad": {"version": "1.3.0", "resolved": "https://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz", "integrity": "sha512-a"},
    "node_modules/@types/node": {"version": "24.1.0", "resolved": "https://registry.npmjs.org/@types/node/-/node-24.1.0.tgz", "integrity": "sha512-b"},
    "node_modules/a/node_modules/left-pad": {"version": "1.2.0", "resolved": "https://registry.npmjs.org/left-pad/-/left-pad-1.2.0.tgz", "integrity": "sha512-c"},
    "node_modules/from-git": {"version": "1.0.0", "resolved": "git+ssh://git@github.com/x/from-git.git#abc", "integrity": "sha512-d"},
    "node_modules/no-hash": {"version": "2.0.0", "resolved": "https://registry.npmjs.org/no-hash/-/no-hash-2.0.0.tgz"},
    "node_modules/alias": {"name": "real-name", "version": "3.0.0", "resolved": "https://registry.npmjs.org/real-name/-/real-name-3.0.0.tgz", "integrity": "sha512-e"},
    "packages/web": {"name": "web", "version": "0.0.0"},
    "node_modules/web": {"resolved": "packages/web", "link": true},
    "node_modules/b/node_modules/bundled": {"version": "1.0.0", "inBundle": true}
  }
}`

func TestParseNPM(t *testing.T) {
	got, err := ParseNPM("package-lock.json", []byte(npmLock))
	if err != nil {
		t.Fatal(err)
	}
	f := "package-lock.json"
	want := []Package{
		{Ecosystem: NPM, Name: "@types/node", Version: "24.1.0", Lockfile: f},
		{Ecosystem: NPM, Name: "from-git", Version: "1.0.0", Source: "git+ssh://git@github.com/x/from-git.git#abc", Lockfile: f},
		{Ecosystem: NPM, Name: "left-pad", Version: "1.2.0", Lockfile: f},
		{Ecosystem: NPM, Name: "left-pad", Version: "1.3.0", Lockfile: f},
		{Ecosystem: NPM, Name: "no-hash", Version: "2.0.0", NoHash: true, Lockfile: f},
		{Ecosystem: NPM, Name: "real-name", Version: "3.0.0", Lockfile: f},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if _, err := ParseNPM(f, []byte("not json")); err == nil {
		t.Fatal("a lockfile that is not JSON parsed")
	}
}

func TestParseGoSum(t *testing.T) {
	sum := "golang.org/x/net v0.30.0 h1:aaa=\ngolang.org/x/net v0.30.0/go.mod h1:bbb=\ngolang.org/x/text v0.20.0/go.mod h1:ccc=\n\nbroken line\n"
	got := ParseGoSum("go.sum", []byte(sum))
	want := []Package{{Ecosystem: Go, Name: "golang.org/x/net", Version: "v0.30.0", Lockfile: "go.sum"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v (a go.mod line alone is never installed code)", got, want)
	}
}

const uvLock = `version = 1
requires-python = ">=3.12"

[[package]]
name = "app"
version = "0.1.0"
source = { virtual = "." }
dependencies = [
    { name = "fastapi" },
]

[package.metadata]
requires-dist = [{ name = "fastapi" }]

[[package]]
name = "fastapi"
version = "0.120.0"
source = { registry = "https://pypi.org/simple" }
sdist = { url = "https://files.pythonhosted.org/fastapi-0.120.0.tar.gz", hash = "sha256:x", upload-time = "2026-09-11T19:09:11.126Z" }

[[package]]
name = "forked"
version = "1.0.0"
source = { git = "https://github.com/x/forked?rev=abc#abc" }

[[package]]
name = "mirror"
version = "2.0.0"
source = { registry = "https://mirror.example/simple" }

[[package]]
name = "local-lib"
version = "0.0.1"
source = { editable = "libs/local" }
`

func TestParseUV(t *testing.T) {
	got := ParseUV("uv.lock", []byte(uvLock))
	want := []Package{
		{Ecosystem: PyPI, Name: "fastapi", Version: "0.120.0", Lockfile: "uv.lock"},
		{Ecosystem: PyPI, Name: "forked", Version: "1.0.0", Source: "git https://github.com/x/forked?rev=abc#abc", Lockfile: "uv.lock"},
		{Ecosystem: PyPI, Name: "mirror", Version: "2.0.0", Source: "https://mirror.example/simple", Lockfile: "uv.lock"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestIsLockfile(t *testing.T) {
	for p, want := range map[string]bool{
		"package-lock.json": true, "web/package-lock.json": true, "go.sum": true, "go.work.sum": true,
		"tools/uv.lock": true, "package.json": false, "go.mod": false, "yarn.lock": false,
	} {
		if IsLockfile(p) != want {
			t.Errorf("IsLockfile(%q) = %v", p, !want)
		}
	}
}

func TestAdded(t *testing.T) {
	p := func(name, version, file string) Package {
		return Package{Ecosystem: NPM, Name: name, Version: version, Lockfile: file}
	}
	for _, c := range []struct {
		name          string
		before, after []Package
		want          []Package
	}{
		{"nothing changed", []Package{p("a", "1.0.0", "x")}, []Package{p("a", "1.0.0", "x")}, []Package{}},
		{"an upgrade", []Package{p("a", "1.0.0", "x")}, []Package{p("a", "1.1.0", "x")}, []Package{p("a", "1.1.0", "x")}},
		{"a removal adds nothing", []Package{p("a", "1.0.0", "x")}, nil, []Package{}},
		{"a version another lockfile had is not new", []Package{p("a", "1.0.0", "x")}, []Package{p("a", "1.0.0", "y")}, []Package{}},
		{"two lockfiles adding one version list it once", nil, []Package{p("a", "2.0.0", "y"), p("a", "2.0.0", "x")}, []Package{p("a", "2.0.0", "x")}},
		{"same name in another ecosystem is new", []Package{p("a", "1.0.0", "x")},
			[]Package{{Ecosystem: PyPI, Name: "a", Version: "1.0.0", Lockfile: "uv.lock"}},
			[]Package{{Ecosystem: PyPI, Name: "a", Version: "1.0.0", Lockfile: "uv.lock"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Added(c.before, c.after); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestAllowed(t *testing.T) {
	got := Allowed(map[string][]byte{
		".whisk/new-packages/next.txt":  []byte("# why\nnext@16.2.4  fixes CVE-2026-1, which the login page is open to\n"),
		".whisk/new-packages/types.txt": []byte("@types/node@24.2.0 the types for Node 24.2\nno-reason@1.0.0\n@scope/no-version reason\n"),
	})
	want := Vouched()
	want["next@16.2.4"] = "fixes CVE-2026-1, which the login page is open to"
	want["@types/node@24.2.0"] = "the types for Node 24.2"
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDecide(t *testing.T) {
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	old, fresh := now.Add(-8*24*time.Hour), now.Add(-2*time.Hour)
	reg := func(name string) Package {
		return Package{Ecosystem: NPM, Name: name, Version: "1.0.0", Lockfile: "package-lock.json"}
	}
	git := reg("forked")
	git.Source = "git+https://github.com/x/forked"
	nohash := reg("nohash")
	nohash.NoHash = true
	ages := map[string]Age{
		AgeKey(reg("old")):     {Published: old},
		AgeKey(reg("fresh")):   {Published: fresh},
		AgeKey(reg("allowed")): {Published: fresh},
		AgeKey(reg("lost")):    {Err: "the registry does not have it"},
		AgeKey(reg("edge")):    {Published: now.Add(-7 * 24 * time.Hour)},
	}
	allow := map[string]string{"allowed@1.0.0": "fixes a hole", "forked@1.0.0": "a fork", "nohash@1.0.0": "x"}
	for _, c := range []struct {
		name string
		pkg  Package
		days int
		want string
	}{
		{"published over a week ago", reg("old"), 0, ""},
		{"published two hours ago", reg("fresh"), 0, CodeTooNew},
		{"exactly a week ago is long enough", reg("edge"), 7, ""},
		{"an exception lets a fresh version through", reg("allowed"), 0, ""},
		{"the registry could not say", reg("lost"), 0, CodeAgeUnknown},
		{"never asked is refused, not passed", reg("unasked"), 0, CodeAgeUnknown},
		{"git is refused even with an exception", git, 0, CodeSource},
		{"no hash is refused even with an exception", nohash, 0, CodeNoHash},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Decide([]Package{c.pkg}, ages, allow, now, c.days)
			code := ""
			if len(got) == 1 {
				code = got[0].Code
			} else if len(got) > 1 {
				t.Fatalf("%d problems for one package", len(got))
			}
			if code != c.want {
				t.Fatalf("got %q, want %q (%+v)", code, c.want, got)
			}
		})
	}
	tooNew := Decide([]Package{reg("fresh")}, ages, nil, now, 7)[0]
	if !tooNew.Ready.Equal(fresh.Add(7 * 24 * time.Hour)) {
		t.Fatalf("ready %v, want a week after %v", tooNew.Ready, fresh)
	}
	msg := Message([]Problem{tooNew}, 7)
	for _, s := range []string{"PACKAGE_TOO_NEW: npm fresh@1.0.0 in package-lock.json", "It can land from", AllowDir} {
		if !strings.Contains(msg, s) {
			t.Fatalf("message lacks %q:\n%s", s, msg)
		}
	}
	if Message(nil, 7) != "" {
		t.Fatal("no problems, yet a message")
	}
}

func TestNeedsAsksOnlyWhatDecideReads(t *testing.T) {
	a := Package{Ecosystem: NPM, Name: "a", Version: "1"}
	b := Package{Ecosystem: NPM, Name: "b", Version: "1", Source: "git+x"}
	c := Package{Ecosystem: NPM, Name: "c", Version: "1"}
	got := Needs([]Package{a, b, c}, map[string]string{"c@1": "why"})
	if !reflect.DeepEqual(got, []Package{a}) {
		t.Fatalf("got %+v", got)
	}
}

func TestAsksForGroupsEachRegistrysQuestions(t *testing.T) {
	r := Registries{NPM: "https://npm.test", Go: "https://goproxy.test", PyPI: "https://pypi.test", Crates: "https://crates.test"}
	ps := []Package{
		{Ecosystem: NPM, Name: "@types/node", Version: "24.1.0"},
		{Ecosystem: NPM, Name: "@types/node", Version: "9.9.9"},
		{Ecosystem: Go, Name: "github.com/BurntSushi/toml", Version: "v1.4.0"},
		{Ecosystem: PyPI, Name: "fastapi", Version: "0.120.0"},
		{Ecosystem: Crate, Name: "serde", Version: "1.0.228"},
		{Ecosystem: Crate, Name: "serde", Version: "9.9.9"},
		{Ecosystem: NPM, Name: "known", Version: "1.0.0"},
	}
	known := map[string]time.Time{AgeKey(ps[6]): time.Unix(1, 0)}
	want := []Ask{
		{Ecosystem: Go, Name: "github.com/BurntSushi/toml", Versions: []string{"v1.4.0"}, URL: "https://goproxy.test/github.com/!burnt!sushi/toml/@v/v1.4.0.info"},
		{Ecosystem: PyPI, Name: "fastapi", Versions: []string{"0.120.0"}, URL: "https://pypi.test/pypi/fastapi/0.120.0/json"},
		{Ecosystem: Crate, Name: "serde", Versions: []string{"1.0.228", "9.9.9"}, URL: "https://crates.test/se/rd/serde"},
		{Ecosystem: NPM, Name: "@types/node", Versions: []string{"24.1.0", "9.9.9"}, URL: "https://npm.test/@types%2Fnode"},
	}
	got := AsksFor(ps, known, r)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AsksFor =\n%+v\nwant\n%+v", got, want)
	}
}

func TestAgesOfReadsEachRegistrysAnswer(t *testing.T) {
	when := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	stamp := when.Format(time.RFC3339)
	npm := Ask{Ecosystem: NPM, Name: "@types/node", Versions: []string{"24.1.0", "9.9.9"}, URL: "https://npm.test/@types%2Fnode"}
	goAsk := Ask{Ecosystem: Go, Name: "github.com/BurntSushi/toml", Versions: []string{"v1.4.0"}, URL: "https://goproxy.test/x"}
	pypi := Ask{Ecosystem: PyPI, Name: "fastapi", Versions: []string{"0.120.0"}, URL: "https://pypi.test/fastapi"}
	gone := Ask{Ecosystem: PyPI, Name: "gone", Versions: []string{"1.0.0"}, URL: "https://pypi.test/gone"}
	crate := Ask{Ecosystem: Crate, Name: "serde", Versions: []string{"1.0.228", "9.9.9"}, URL: "https://crates.test/se/rd/serde"}
	answers := []Answer{
		{Ask: npm, Body: []byte(`{"time":{"24.1.0":"` + stamp + `","created":"x"}}`)},
		{Ask: goAsk, Body: []byte(`{"Version":"v1.4.0","Time":"` + stamp + `"}`)},
		{Ask: pypi, Body: []byte(`{"urls":[{"upload_time_iso_8601":"` + when.Add(time.Hour).Format(time.RFC3339) + `"},{"upload_time_iso_8601":"` + stamp + `"}]}`)},
		{Ask: gone, Err: errors.New("the registry does not have it")},
		{Ask: crate, Body: []byte("{\"vers\":\"1.0.227\",\"pubtime\":\"2020-01-01T00:00:00Z\"}\n{\"vers\":\"1.0.228\",\"pubtime\":\"" + stamp + "\"}\n")},
	}
	got := AgesOf(map[string]time.Time{}, answers)
	for _, p := range []Package{
		{Ecosystem: NPM, Name: "@types/node", Version: "24.1.0"},
		{Ecosystem: Go, Name: "github.com/BurntSushi/toml", Version: "v1.4.0"},
		{Ecosystem: PyPI, Name: "fastapi", Version: "0.120.0"},
		{Ecosystem: Crate, Name: "serde", Version: "1.0.228"},
	} {
		if a := got[AgeKey(p)]; !a.Published.Equal(when) || a.Err != "" {
			t.Errorf("%s: got %+v, want %v", AgeKey(p), a, when)
		}
	}
	for _, p := range []Package{
		{Ecosystem: NPM, Name: "@types/node", Version: "9.9.9"},
		{Ecosystem: PyPI, Name: "gone", Version: "1.0.0"},
		{Ecosystem: Crate, Name: "serde", Version: "9.9.9"},
	} {
		if a := got[AgeKey(p)]; a.Err == "" || !a.Published.IsZero() {
			t.Errorf("%s: got %+v, want why it is unknown", AgeKey(p), a)
		}
	}
	kept := AgesOf(map[string]time.Time{"npm known 1.0.0": when}, nil)
	if a := kept["npm known 1.0.0"]; !a.Published.Equal(when) || a.Err != "" {
		t.Errorf("a version already learned stays: %+v", a)
	}
}

func TestCratePathFollowsTheSparseIndex(t *testing.T) {
	for name, want := range map[string]string{"a": "1/a", "cc": "2/cc", "syn": "3/s/syn", "serde": "se/rd/serde"} {
		if got := cratePath(name); got != want {
			t.Errorf("cratePath(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestAdmittedStartsAfreshWhenFull(t *testing.T) {
	when := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	seen := map[string]time.Time{"a": when, "b": when}
	if got := admitted(seen, map[string]time.Time{"c": when}, 3); len(got) != 3 {
		t.Errorf("with room it keeps what it saw: %v", got)
	}
	if got := admitted(seen, map[string]time.Time{"c": when, "d": when}, 3); len(got) != 2 || !got["c"].Equal(when) {
		t.Errorf("when full it keeps only what it learned: %v", got)
	}
	if len(seen) != 2 {
		t.Errorf("admitted changed what it was given: %v", seen)
	}
}

func TestPseudoTime(t *testing.T) {
	for v, want := range map[string]string{
		"v1.31.0-20230802163732-1c33ebd9ecfa.1": "2023-08-02T16:37:32Z",
		"v0.0.0-20261117022153-47142ee672c1":    "2026-11-17T02:21:53Z",
		"v1.2.4-0.20240101000000-abcdefabcdef":  "2024-01-01T00:00:00Z",
		"v1.2.3":                                "",
	} {
		got := PseudoTime(v)
		if (want == "" && !got.IsZero()) || (want != "" && got.Format(time.RFC3339) != want) {
			t.Errorf("PseudoTime(%q) = %v, want %q", v, got, want)
		}
	}
}

func TestVouchedVersionsPassTheWaitForEveryApp(t *testing.T) {
	if Vouched()["minimatch@11.0.10"] == "" {
		t.Fatalf("the versions Whisk vouches for are %v, without the minimatch its templates ship", Vouched())
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	allow := Allowed(map[string][]byte{})
	cases := []struct {
		name string
		pkg  Package
		want int
	}{
		{"a version Whisk vouches for, in an app with no exception of its own", Package{Ecosystem: NPM, Name: "minimatch", Version: "11.0.10", Lockfile: "package-lock.json"}, 0},
		{"another version of the same package", Package{Ecosystem: NPM, Name: "minimatch", Version: "11.0.11", Lockfile: "package-lock.json"}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ages := map[string]Age{AgeKey(c.pkg): {Published: now.Add(-6 * 24 * time.Hour)}}
			if got := Decide([]Package{c.pkg}, ages, allow, now, DefaultDays); len(got) != c.want {
				t.Errorf("Decide = %v, want %d problems", got, c.want)
			}
		})
	}
	mine := Allowed(map[string][]byte{"x": []byte("minimatch@11.0.10 my own reason\n")})
	if mine["minimatch@11.0.10"] != "my own reason" {
		t.Errorf("an app's own reason gave way to Whisk's: %q", mine["minimatch@11.0.10"])
	}
}

func TestParseCargo(t *testing.T) {
	lock := `version = 4

[[package]]
name = "flow-sign"
version = "0.0.0"
dependencies = [
 "hex",
]

[[package]]
name = "hex"
version = "0.4.3"
source = "registry+https://github.com/rust-lang/crates.io-index"
checksum = "7f24254aa9a54b5c858eaee2f5bccdb46aaf0e486a595ed5fd8f86ba55232a70"

[[package]]
name = "forked"
version = "1.0.0"
source = "git+https://example.com/forked#abc"
`
	got := ParseCargo("flow/Cargo.lock", []byte(lock))
	want := []Package{
		{Ecosystem: Crate, Name: "forked", Version: "1.0.0", Source: "git+https://example.com/forked#abc", NoHash: true, Lockfile: "flow/Cargo.lock"},
		{Ecosystem: Crate, Name: "hex", Version: "0.4.3", Lockfile: "flow/Cargo.lock"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}
