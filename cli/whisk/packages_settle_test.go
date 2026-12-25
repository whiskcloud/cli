package whisk

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/whisk-run/contract/supply"
)

func TestPlanSettle(t *testing.T) {
	cutoff := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	tooNew := func(eco, name, version, lock, settle string) supply.Problem {
		return supply.Problem{Code: supply.CodeTooNew, Settle: settle,
			Package: supply.Package{Ecosystem: eco, Name: name, Version: version, Lockfile: lock}}
	}
	chrono := tooNew(supply.Crate, "chrono", "0.4.46", "Cargo.lock", "0.4.45")
	serde := tooNew(supply.Crate, "serde", "1.0.300", "Cargo.lock", "1.0.299")
	noOlder := tooNew(supply.Crate, "fresh", "0.1.0", "Cargo.lock", "")
	vite := tooNew(supply.NPM, "vite", "8.4.0", "web/package-lock.json", "8.3.2")
	esbuild := tooNew(supply.NPM, "esbuild", "0.30.1", "web/package-lock.json", "")
	idna := tooNew(supply.PyPI, "idna", "3.22", "sync/uv.lock", "")
	gomod := tooNew(supply.Go, "golang.org/x/net", "v0.50.0", "go.sum", "")
	git := supply.Problem{Code: supply.CodeSource, Package: supply.Package{Ecosystem: supply.NPM, Name: "forked", Lockfile: "web/package-lock.json"}}
	steps := planSettle([]supply.Problem{chrono, serde, noOlder, vite, esbuild, idna, gomod, git}, cutoff)
	want := []settleStep{
		{Dir: ".", Ecosystem: supply.Crate, Lockfile: "Cargo.lock", Packages: []supply.Package{chrono.Package, serde.Package},
			Commands: [][]string{
				{"cargo", "update", "-p", "chrono@0.4.46", "--precise", "0.4.45"},
				{"cargo", "update", "-p", "serde@1.0.300", "--precise", "1.0.299"},
			}},
		{Dir: "sync", Ecosystem: supply.PyPI, Lockfile: "sync/uv.lock", Packages: []supply.Package{idna.Package},
			Commands: [][]string{{"uv", "lock", "--upgrade-package", "idna", "--exclude-newer-package", "idna=2026-12-06T00:00:00Z"}}},
		{Dir: "web", Ecosystem: supply.NPM, Lockfile: "web/package-lock.json", Packages: []supply.Package{vite.Package, esbuild.Package},
			Commands: [][]string{{"npm", "install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", "--before=2026-12-06T00:00:00Z"}}},
	}
	if !reflect.DeepEqual(steps, want) {
		t.Fatalf("steps\n got %+v\nwant %+v", steps, want)
	}
}

func TestNPMKeysToDropAreOnlyThoseVersions(t *testing.T) {
	entries := map[string]npmEntry{
		"":                                 {Name: "app"},
		"node_modules/vite":                {Version: "8.4.0"},
		"node_modules/a/node_modules/vite": {Version: "8.4.0"},
		"node_modules/b/node_modules/vite": {Version: "7.0.0"},
		"node_modules/alias":               {Name: "vite", Version: "8.4.0"},
		"node_modules/a":                   {Version: "1.0.0"},
	}
	got := npmKeysToDrop(entries, []supply.Package{{Ecosystem: supply.NPM, Name: "vite", Version: "8.4.0"}})
	slices.Sort(got)
	want := []string{"node_modules/a/node_modules/vite", "node_modules/alias", "node_modules/vite"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSettledKeysAreTheTooNewOnesThatWentAway(t *testing.T) {
	p := func(code, name string) supply.Problem {
		return supply.Problem{Code: code, Package: supply.Package{Ecosystem: supply.Crate, Name: name, Version: "1.0.0", Lockfile: "Cargo.lock"}}
	}
	got := settledKeys([]supply.Problem{p(supply.CodeTooNew, "a"), p(supply.CodeTooNew, "b"), p(supply.CodeSource, "c")},
		[]supply.Problem{p(supply.CodeTooNew, "b")})
	if !reflect.DeepEqual(got, []string{"crates.io a@1.0.0 in Cargo.lock"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSettleFailuresKeepTheErrorOnce(t *testing.T) {
	cargo := "    Updating crates.io index\nerror: failed to select a version for the requirement `chrono = \"^0.4.46\"`\ncandidate versions found which didn't match: 0.4.45\nrequired by package `rt v0.1.0`\n"
	if got := firstError(cargo, nil); got != "error: failed to select a version for the requirement `chrono = \"^0.4.46\"`" {
		t.Fatalf("got %q", got)
	}
	f := settleFailure{Dir: ".", Command: []string{"cargo", "update"}}
	if got := uniqueFailures([]settleFailure{f, f, {Dir: "web", Command: f.Command}}); len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestReadyCommandWords(t *testing.T) {
	for _, c := range []struct {
		word, want string
		ok         bool
	}{
		{"cargo", supply.Crate, true}, {"Crates.io", supply.Crate, true}, {"npm", supply.NPM, true},
		{"uv", supply.PyPI, true}, {"maven", "", false},
	} {
		if got, ok := ecosystemNamed(c.word); got != c.want || ok != c.ok {
			t.Fatalf("%s: got %q %v", c.word, got, ok)
		}
		if unknown := unknownEcosystem(c.word); (unknown == nil) != c.ok {
			t.Fatalf("%s: unknown %v", c.word, unknown)
		}
	}
	if none := readyRefusal(supply.Crate, "fresh", nil, 7); none == nil || none.Error() == "" {
		t.Fatal("a package with nothing old enough must be refused")
	}
	if none := readyRefusal(supply.Crate, "settled", []readyVersion{{}}, 7); none != nil {
		t.Fatalf("a package with a release old enough: %v", none)
	}
}
