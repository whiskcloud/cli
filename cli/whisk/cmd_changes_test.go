package whisk

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/whisk-run/contract/custom"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/output"
)

func put(t *testing.T, dir, p, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(p))
	must(t, os.MkdirAll(filepath.Dir(full), 0o755))
	must(t, os.WriteFile(full, []byte(content), 0o644))
}

func TestForkVerdict(t *testing.T) {
	cases := []struct {
		name string
		ch   doctor.Changes
		want string
	}{
		{"not a fork", doctor.Changes{}, "does not follow one of Whisk's products"},
		{"no release yet", doctor.Changes{Fork: &doctor.Fork{}}, "holds none of its product's releases yet"},
		{"a fork", doctor.Changes{Fork: &doctor.Fork{Base: "abc", Release: "CRM release 3"}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := forkVerdict(c.ch, "whisk changes")
			if c.want == "" && e != nil || c.want != "" && (e == nil || e.Code != "INVALID_REQUEST" || !strings.Contains(e.Message, c.want)) {
				t.Errorf("forkVerdict = %+v", e)
			}
		})
	}
}

func TestDraftRequest(t *testing.T) {
	cases := []struct {
		name   string
		draft  string
		asked  string
		checks []string
		issues []string
		says   string
		want   string
	}{
		{"fine, asked is trimmed", "tell-the-warehouse", " When a deal is won, tell the warehouse. ", []string{"a.test.ts"}, []string{""}, "", "When a deal is won, tell the warehouse."},
		{"a name that is not one", "Tell_Warehouse", "", nil, nil, `"Tell_Warehouse" is not a name for a change.`, ""},
		{"asked at length", "regions", strings.Repeat("a", custom.AskedMax+1), nil, nil, "--asked is over 1000 characters.", ""},
		{"asked at the limit", "regions", strings.Repeat("a", custom.AskedMax), nil, nil, "", strings.Repeat("a", custom.AskedMax)},
		{"a check that is not there", "regions", "", []string{"ok.test.ts", "custom/server/test/regions.test.ts"}, []string{"", "is not a file in this checkout"}, "--check custom/server/test/regions.test.ts is not a file in this checkout.", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			asked, e := draftRequest(c.draft, c.asked, c.checks, c.issues)
			if c.says == "" && (e != nil || asked != c.want) || c.says != "" && (e == nil || e.Message != c.says) {
				t.Errorf("draftRequest = %q, %+v", asked, e)
			}
		})
	}
}

func TestCheckIssue(t *testing.T) {
	cases := []struct {
		path   string
		isFile bool
		want   string
	}{
		{"custom/server/test/warehouse.test.ts", true, ""},
		{"custom/server/test/regions.test.ts", false, "is not a file in this checkout"},
		{"src/index.ts", true, "is not a test: a check is a test the app's tests run, such as a *.test.ts file"},
		{"custom/**/*.test.ts", true, custom.PathProblem("custom/**/*.test.ts", false)},
		{"../x.test.ts", true, custom.PathProblem("../x.test.ts", false)},
	}
	for _, c := range cases {
		if got := checkIssue(c.path, c.isFile); got != c.want || strings.Contains(c.path, "*") && !strings.Contains(got, "pattern") {
			t.Errorf("checkIssue(%q, %v) = %q, want %q", c.path, c.isFile, got, c.want)
		}
	}
}

func TestPlanDraft(t *testing.T) {
	uncovered := []string{"custom/server/test/warehouse.test.ts", "custom/server/warehouse.ts", "src/index.ts"}
	existing := &custom.Change{Name: "tell-the-warehouse", Asked: "Tell it.", Touches: []string{"custom/server/warehouse.ts"}, Checks: []string{"custom/server/test/warehouse.test.ts"}}
	cases := []struct {
		name      string
		draft     string
		asked     string
		checks    []string
		existing  *custom.Change
		uncovered []string
		problems  []custom.Problem
		says      string
		wantFiles int
	}{
		{"a new record names every uncovered file", "tell-the-warehouse", "Tell it.", nil, nil, uncovered, nil, "", 3},
		{"a later file is added to the record there", "tell-the-warehouse", "", nil, existing, []string{"custom/web/stock.tsx"}, nil, "", 2},
		{"nothing to name", "regions", "Regions.", nil, nil, nil, nil, "Nothing differs from CRM release 3 that no record names, so a record of regions would name nothing.", 0},
		{"asked is missing", "tell-the-warehouse", "", nil, nil, uncovered, nil, "A record says what the business asked for, and --asked is not there.", 0},
		{"no tests among the files", "regions", "A region.", nil, nil, []string{"src/regions.ts"}, nil, "None of the files is a test, and a record names the tests that prove its change works.", 0},
		{"an unreadable record", "regions", "", nil, nil, uncovered, []custom.Problem{{Message: "names nothing in touches"}},
			"custom/changes/regions.yaml is there and cannot be read: it names nothing in touches.", 0},
		{"an existing record needs nothing new", "tell-the-warehouse", "", nil, existing, nil, nil, "", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, e := planDraft(c.draft, c.asked, c.checks, c.existing, c.uncovered, c.problems, "CRM release 3")
			if c.says != "" {
				if e == nil || e.Code != "INVALID_REQUEST" || e.Message != c.says {
					t.Fatalf("planDraft = %+v, %+v", got, e)
				}
				return
			}
			if e != nil || got.Name != c.draft || len(got.Touches) != c.wantFiles || len(got.Checks) == 0 {
				t.Errorf("planDraft = %+v, %+v", got, e)
			}
		})
	}
}

func TestDraftSummaryAndRecord(t *testing.T) {
	c := custom.Change{Name: "tell-the-warehouse", Asked: "When a deal is won, tell the warehouse.",
		Touches: []string{"custom/server/test/warehouse.test.ts", "custom/server/warehouse.ts", "src/index.ts"}, Checks: []string{"custom/server/test/warehouse.test.ts"}}
	head := "Wrote custom/changes/tell-the-warehouse.yaml: tell-the-warehouse, naming 3 files and checked by custom/server/test/warehouse.test.ts."
	if got := draftSummary("custom/changes/tell-the-warehouse.yaml", c, nil); !slices.Equal(got, []string{head}) {
		t.Errorf("summary %q", got)
	}
	one := draftSummary("custom/changes/tell-the-warehouse.yaml", c, []string{"migrations/1.sql"})
	two := draftSummary("custom/changes/tell-the-warehouse.yaml", c, []string{"migrations/1.sql", "migrations/2.sql"})
	if len(one) != 2 || !strings.HasPrefix(one[1], "migrations/1.sql is Whisk's SQL") || !strings.HasPrefix(two[1], "migrations/1.sql and migrations/2.sql are Whisk's SQL") {
		t.Errorf("sql lines %q %q", one, two)
	}
	if got := whiskSQLOf([]string{"src/a.ts", "migrations/1.sql"}); len(got) > 1 {
		t.Errorf("whiskSQLOf %v", got)
	}
	src, err := recordYAML(c)
	want := "asked: When a deal is won, tell the warehouse.\ntouches:\n  - custom/server/test/warehouse.test.ts\n  - custom/server/warehouse.ts\n  - src/index.ts\nchecks:\n  - custom/server/test/warehouse.test.ts\n"
	if err != nil || string(src) != want {
		t.Errorf("record:\n%s\nwant:\n%s", src, want)
	}
	if back, ps := custom.ParseChange("tell-the-warehouse", src); len(ps) != 0 || back.Asked != c.Asked || len(back.Touches) != 3 {
		t.Errorf("record read back: %+v %+v", back, ps)
	}
}

func TestChangesLines(t *testing.T) {
	fork := &doctor.Fork{Release: "CRM release 3", Base: "abc"}
	change := custom.Change{Name: "tell-the-warehouse", Asked: "Tell it.", Touches: []string{"a.ts", "b.ts"}, Checks: []string{"a.test.ts"}}
	p := output.Printer{}
	cases := []struct {
		name string
		ch   doctor.Changes
		want []string
	}{
		{"as Whisk made it", doctor.Changes{Fork: fork}, []string{"This copy is CRM release 3 as Whisk made it, with no changes of its own."}},
		{"one change", doctor.Changes{Fork: fork, Changes: []custom.Change{change}}, []string{
			"CRM release 3, with 1 change of the business's own:",
			"\ntell-the-warehouse\n  Tell it.\n  touches a.ts, b.ts\n  checked by a.test.ts"}},
		{"files no record names", doctor.Changes{Fork: fork, Uncovered: []string{"a.ts", "b.ts"}}, []string{
			"CRM release 3, with no record of a change of the business's own yet.",
			"\n2 files differ from CRM release 3 and no change names them: a.ts and b.ts.",
			"whisk changes draft <name> --asked \"<what the business asked for>\" writes a record naming them; whisk deploy refuses the code until one does."}},
		{"an unreadable record", doctor.Changes{Fork: fork, Problems: map[string][]custom.Problem{"custom/changes/x.yaml": {{Message: "names nothing in touches"}}}}, []string{
			"CRM release 3, with no record of a change of the business's own yet.",
			"\ncustom/changes/x.yaml cannot be read: names nothing in touches"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := changesLines(c.ch, p); !slices.Equal(got, c.want) {
				t.Errorf("lines\n got %q\nwant %q", got, c.want)
			}
		})
	}
	if r := changesResult(doctor.Changes{Fork: fork}); r["release"] != "CRM release 3" || len(r["changes"].([]custom.Change)) != 0 {
		t.Errorf("result %v", r)
	}
}

func TestDrafted(t *testing.T) {
	for _, tc := range []struct {
		name      string
		c         custom.Change
		uncovered []string
		asked     string
		checks    []string
		want      custom.Change
	}{
		{"a new record takes the tests among its files", custom.Change{Name: "a"}, []string{"src/a.ts", "src/test/a.ts", "src/b.test.ts"}, "", nil,
			custom.Change{Name: "a", Touches: []string{"src/a.ts", "src/test/a.ts", "src/b.test.ts"}, Checks: []string{"src/test/a.ts", "src/b.test.ts"}}},
		{"given checks win", custom.Change{Name: "a"}, []string{"src/a.ts", "src/b.test.ts"}, "Do a.", []string{"src/c.test.ts"},
			custom.Change{Name: "a", Asked: "Do a.", Touches: []string{"src/a.ts", "src/b.test.ts"}, Checks: []string{"src/c.test.ts"}}},
		{"a record there keeps what it says", custom.Change{Name: "a", Asked: "Do a.", Touches: []string{"src/a.ts"}, Checks: []string{"src/a.test.ts"}}, []string{"src/b.ts", "src/b.test.ts"}, "", nil,
			custom.Change{Name: "a", Asked: "Do a.", Touches: []string{"src/a.ts", "src/b.ts", "src/b.test.ts"}, Checks: []string{"src/a.test.ts"}}},
		{"and says what was asked anew", custom.Change{Name: "a", Asked: "Do a.", Touches: []string{"src/a.ts"}, Checks: []string{"src/a.test.ts"}}, nil, "Do a, and b.", []string{"src/a.test.ts"},
			custom.Change{Name: "a", Asked: "Do a, and b.", Touches: []string{"src/a.ts"}, Checks: []string{"src/a.test.ts"}}},
	} {
		got := drafted(tc.c, tc.uncovered, tc.asked, tc.checks)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: drafted = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
