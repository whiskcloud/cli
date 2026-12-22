package whisk

import (
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/supply"
)

func TestPlanScanFix(t *testing.T) {
	finding := func(pkg, eco, version, fixed, sev, where, path, id string) api.PackageFinding {
		return api.PackageFinding{ID: id, Package: pkg, Ecosystem: eco, Version: version, Fixed: fixed, Severity: apitypes.PackageSeverity(sev), Where: apitypes.PackageWhere(where), Path: path, Reach: api.ReachUnknown}
	}
	spawn := finding("cross-spawn", "npm", "7.0.6", "7.1.0", "critical", "source", "web/package-lock.json", "CVE-2026-137199")
	pgx := finding("github.com/jackc/pgx/v5", "Go", "5.7.2", "5.9.0", "high", "source", "go.mod", "CVE-2026-33815")
	pgx2 := finding("github.com/jackc/pgx/v5", "Go", "5.7.2", "5.9.2", "high", "source", "go.mod", "CVE-2026-41889")
	glob := finding("glob", "npm", "11.1.0", "13.0.7", "medium", "source", "web/package-lock.json", "CVE-2026-118773")
	image := finding("libzstd1", "", "1.5.4", "1.5.4+deb12u1", "high", "image", "", "CVE-2026-124851")
	stdlib := finding("stdlib", "Go", "1.24.1", "1.24.5", "high", "source", "go.mod", "GO-2026-1")
	uv := finding("jinja2", "PyPI", "3.1.4", "3.1.6", "high", "source", "api/uv.lock", "CVE-2026-2")
	compiled := finding("golang.org/x/net", "Go", "0.62.0", "0.64.0", "high", "image", "server-go/go.mod", "CVE-2026-97044")
	notCalled := spawn
	notCalled.Reach = api.ReachNotCalled
	outside := finding("left-pad", "npm", "1.0.0", "1.0.1", "high", "source", "../other/package-lock.json", "CVE-2026-3")

	cases := []struct {
		name    string
		in      []api.PackageFinding
		steps   []fixStep
		skipped int
	}{
		{"nothing", nil, nil, 0},
		{"an npm finding is updated in its lockfile's folder", []api.PackageFinding{spawn}, []fixStep{{
			Dir: "web", Ecosystem: supply.NPM, Lockfile: "web/package-lock.json",
			Packages: []fixPackage{{Name: "cross-spawn", From: "7.0.6", Fixed: "7.1.0", ID: "CVE-2026-137199", Severity: "critical"}},
			Commands: [][]string{{"npm", "update", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", "cross-spawn"}},
		}}, 0},
		{"two advisories on one Go module take the later fix", []api.PackageFinding{pgx, pgx2}, []fixStep{{
			Dir: ".", Ecosystem: supply.Go, Lockfile: "go.mod",
			Packages: []fixPackage{{Name: "github.com/jackc/pgx/v5", From: "5.7.2", Fixed: "5.9.2", ID: "CVE-2026-33815, CVE-2026-41889", Severity: "high"}},
			Commands: [][]string{{"go", "get", "github.com/jackc/pgx/v5@v5.9.2"}, {"go", "mod", "tidy"}},
		}}, 0},
		{"a live package is updated in the lockfile that names it", []api.PackageFinding{compiled}, []fixStep{{
			Dir: "server-go", Ecosystem: supply.Go, Lockfile: "server-go/go.mod",
			Packages: []fixPackage{{Name: "golang.org/x/net", From: "0.62.0", Fixed: "0.64.0", ID: "CVE-2026-97044", Severity: "high"}},
			Commands: [][]string{{"go", "get", "golang.org/x/net@v0.64.0"}, {"go", "mod", "tidy"}},
		}}, 0},
		{"a uv lockfile", []api.PackageFinding{uv}, []fixStep{{
			Dir: "api", Ecosystem: supply.PyPI, Lockfile: "api/uv.lock",
			Packages: []fixPackage{{Name: "jinja2", From: "3.1.4", Fixed: "3.1.6", ID: "CVE-2026-2", Severity: "high"}},
			Commands: [][]string{{"uv", "lock", "--upgrade-package", "jinja2"}},
		}}, 0},
		{"medium findings and ones the code does not call wait", []api.PackageFinding{glob, notCalled}, nil, 0},
		{"the image, Go itself and a path outside the app are for a person", []api.PackageFinding{image, stdlib, outside}, nil, 3},
	}
	for _, c := range cases {
		steps, skipped := planScanFix(c.in)
		if !reflect.DeepEqual(steps, c.steps) {
			t.Errorf("%s: steps\n got %+v\nwant %+v", c.name, steps, c.steps)
		}
		if len(skipped) != c.skipped {
			t.Errorf("%s: %d skipped, want %d", c.name, len(skipped), c.skipped)
		}
	}
}

func TestFixVersions(t *testing.T) {
	cases := []struct {
		installed, fixed string
		reaches          bool
	}{
		{"7.1.2", "7.1.0", true},
		{"7.1.0", "7.1.0", true},
		{"7.0.6", "7.1.0", false},
		{"v5.9.2", "5.9.0", true},
		{"0.58.0", "0.58.1-0.20261009181718-2f1f834330b2", false},
		{"0.59.0", "0.58.1-0.20261009181718-2f1f834330b2", true},
	}
	for _, c := range cases {
		if got := reachesFix(c.installed, c.fixed); got != c.reaches {
			t.Errorf("reachesFix(%s, %s) = %v, want %v", c.installed, c.fixed, got, c.reaches)
		}
	}
}

func TestAllowLines(t *testing.T) {
	existing := "# Versions under a week old that fix a serious advisory, written by whisk scan --fix.\n" +
		"cross-spawn@7.1.0 fixes CVE-2026-137199 (critical)\n@scope/pkg@1.0.1 fixes CVE-2026-9 (high)\n"
	got := allowLines(existing, []supply.Package{{Name: "cross-spawn", Version: "7.1.2"}, {Name: "vite", Version: "8.4.1"}},
		map[string]string{"cross-spawn": "CVE-2026-137199 (critical)", "vite": "CVE-2026-5 (high)"})
	want := "# Versions under a week old that fix a serious advisory, written by whisk scan --fix.\n" +
		"@scope/pkg@1.0.1 fixes CVE-2026-9 (high)\n" +
		"cross-spawn@7.1.2 fixes CVE-2026-137199 (critical)\n" +
		"vite@8.4.1 fixes CVE-2026-5 (high)\n"
	if got != want {
		t.Errorf("allowLines\n got %q\nwant %q", got, want)
	}
	if allowed := supply.Allowed(map[string][]byte{"f": []byte(got)}); allowed["cross-spawn@7.1.2"] == "" || allowed["@scope/pkg@1.0.1"] == "" {
		t.Errorf("the deploy's check does not read the lines back: %v", allowed)
	}
}

func TestGitignoreKeepsAllow(t *testing.T) {
	cases := []struct {
		in, want string
		changed  bool
	}{
		{"node_modules/\n.whisk/\n.env\n", "node_modules/\n.whisk/*\n!.whisk/new-packages/\n.env\n", true},
		{"/.whisk\n", "/.whisk/*\n!.whisk/new-packages/\n", true},
		{"node_modules/\n.whisk/dev/\n", "node_modules/\n.whisk/dev/\n", false},
		{".whisk/*\n!.whisk/new-packages/\n", ".whisk/*\n!.whisk/new-packages/\n", false},
	}
	for _, c := range cases {
		got, changed := gitignoreKeepsAllow(c.in)
		if got != c.want || changed != c.changed {
			t.Errorf("gitignoreKeepsAllow(%q) = %q, %v; want %q, %v", c.in, got, changed, c.want, c.changed)
		}
	}
}
