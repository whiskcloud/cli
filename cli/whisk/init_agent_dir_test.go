package whisk

import (
	"errors"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/hostfiles"
	"github.com/whisk-run/cli/internal/output"
)

func TestInitStep(t *testing.T) {
	for _, c := range []struct {
		name                        string
		template                    string
		noTemplate, empty, hasManif bool
		want                        initAction
	}{
		{"a template into an empty folder", "go", false, true, false, initWriteTemplate},
		{"a template into an empty folder that has a manifest", "go", false, true, true, initWriteTemplate},
		{"a template beside agent files only", "ts", false, true, false, initWriteTemplate},
		{"a template into code", "ts", false, false, false, initRefuseTemplate},
		{"a template into code that has a manifest", "ts", false, false, true, initKeep},
		{"no template named", "", false, true, false, initKeep},
		{"templates turned off", "go", true, true, false, initKeep},
		{"templates turned off over code", "go", true, false, false, initKeep},
	} {
		if got := initStep(c.template, c.noTemplate, c.empty, c.hasManif); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestTemplateRefusal(t *testing.T) {
	e := templateRefusal("ts", []string{"package.json"})
	if e.Code != "INVALID_REQUEST" || !strings.Contains(e.Message, "this one holds package.json.") || !strings.Contains(e.Fix, "without --template") || !strings.Contains(e.Fix, "whisk init --template ts in a new folder") {
		t.Errorf("%+v", e)
	}
	if files, _ := e.Details["files"].([]string); strings.Join(files, ",") != "package.json" {
		t.Errorf("files: %v", e.Details["files"])
	}
	many := templateRefusal("go", []string{"a", "b", "c", "d", "e", "f", "g"})
	if !strings.Contains(many.Message, "a, b, c, d, e and 2 more.") {
		t.Errorf("%q", many.Message)
	}
}

func TestTemplateError(t *testing.T) {
	names := []string{"go", "ts"}
	hook := &output.Error{Code: "TEMPLATE_UNAVAILABLE", Message: "m"}
	if got := templateError(hook, names); !errors.Is(got, hook) {
		t.Errorf("an output error was replaced: %v", got)
	}
	var exists, unknown *output.Error
	if !errors.As(templateError(errors.New("main.go exists; not overwritten"), names), &exists) || exists.Code != "INVALID_REQUEST" || !strings.Contains(exists.Fix, "Move that file aside") || len(exists.Details["templates"].([]string)) != 2 {
		t.Errorf("%+v", exists)
	}
	if !errors.As(templateError(errors.New("no such template"), names), &unknown) || unknown.Message != "no such template" || unknown.Fix != "Use --template ts, py, go, next, astro, shop or site." {
		t.Errorf("%+v", unknown)
	}
}

func TestInitSlug(t *testing.T) {
	for _, c := range []struct {
		name, base, want, fix string
	}{
		{"", "my-crm", "my-crm", ""},
		{"", "My CRM", "my-crm", ""},
		{"", "!", "", "Pass --name <slug>."},
		{"shop", "ignored", "shop", ""},
		{"Bad Name", "my-crm", "", "Choose 3 to 40 characters of a-z, 0-9 and single hyphens."},
	} {
		got, refusal := initSlug(c.name, c.base)
		if c.fix == "" && (refusal != nil || got != c.want) || c.fix != "" && (refusal == nil || refusal.Fix != c.fix || refusal.Code != "INVALID_REQUEST") {
			t.Errorf("initSlug(%q, %q) = %q %+v", c.name, c.base, got, refusal)
		}
	}
}

func TestInitFiles(t *testing.T) {
	if got := manifestPresent(false, initWriteTemplate); !got {
		t.Error("a template brings its manifest")
	}
	if manifestPresent(false, initKeep) || !manifestPresent(true, initKeep) {
		t.Error("manifestPresent")
	}
	for _, c := range []struct {
		name           string
		present, wrote bool
		templated      []string
		want           string
	}{
		{"an existing manifest is kept", true, false, nil, "whisk.yaml"},
		{"a template that wrote it", true, false, []string{"main.go", "whisk.yaml"}, ""},
		{"a template that did not", true, false, []string{"main.go"}, "whisk.yaml"},
		{"a manifest written now", false, true, nil, ""},
	} {
		if got := keptManifest(c.present, c.wrote, c.templated); strings.Join(got, ",") != c.want || got == nil {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if initNameMismatch("crm", "crm", "crm") != nil || initNameMismatch("crm", "crm", "") != nil || initNameMismatch("crm", "other", "") != nil {
		t.Error("only a --name that disagrees with whisk.yaml is refused")
	}
	if e := initNameMismatch("crm", "other", "other"); e == nil || e.Message != `whisk.yaml names the app "crm" but --name says "other".` || e.Fix != "Change name in whisk.yaml or drop --name." {
		t.Errorf("%+v", e)
	}
	merged, note, write := gitignorePlan("node_modules\n")
	if !write || !strings.Contains(merged, ".whisk/dev/") || !strings.HasPrefix(note, ".gitignore (") {
		t.Errorf("%q %q %v", merged, note, write)
	}
	if _, _, again := gitignorePlan(merged); again {
		t.Error("a gitignore that already has the lines was written again")
	}
	if got := initWrote([]string{"main.go"}, true, ".gitignore (.env*)", true, []string{"g.yaml"}); strings.Join(got, "|") != "main.go|whisk.yaml|.gitignore (.env*)|g.yaml" {
		t.Errorf("%v", got)
	}
	if got := initWrote(nil, false, "x", false, nil); len(got) != 0 || got == nil {
		t.Errorf("%v", got)
	}
	if got := wroteWithBinding([]string{"a"}); strings.Join(got, "|") != "a|"+config.BindingPath {
		t.Errorf("%v", got)
	}
	if !shouldCreate(false, false) || shouldCreate(true, false) || shouldCreate(false, true) {
		t.Error("shouldCreate")
	}
	if wroteLine([]string{"a", "b"}, "crm") != "Wrote a, b for crm.\n" {
		t.Error("wroteLine")
	}
}

func TestInitResultAndReport(t *testing.T) {
	host := hostfiles.Found{Files: []string{"Procfile"}, Notes: []string{"set STRIPE_KEY"}}
	r := initResult("crm", []string{"whisk.yaml"}, []string{}, host)
	if r["name"] != "crm" || r["from"] == nil || r["todo"] == nil {
		t.Errorf("%v", r)
	}
	if bare := initResult("crm", nil, nil, hostfiles.Found{}); bare["from"] != nil || bare["todo"] != nil {
		t.Errorf("%v", bare)
	}
	binding := config.Binding{Org: "acme", App: "crm"}
	final := initFinalResult(r, true, true, binding)
	if final["created"] != true || final["org"] != "acme" || final["binding"] != binding || final["next"] != "whisk doctor, then whisk deploy" || r["created"] != nil {
		t.Errorf("%v", final)
	}
	if unbound := initFinalResult(r, false, false, config.Binding{}); unbound["created"] != false || unbound["org"] != nil || unbound["binding"] != nil {
		t.Errorf("%v", unbound)
	}
	for _, c := range []struct {
		name  string
		wrote []string
		kept  []string
		host  hostfiles.Found
		app   *createdApp
		bound bool
		want  string
	}{
		{"written, not created", []string{"whisk.yaml", ".gitignore (.env*)"}, nil, hostfiles.Found{}, nil, false, ""},
	} {
		got := initReport(c.wrote, c.kept, c.host, c.app, c.bound, binding, "crm")
		if !strings.HasPrefix(got, "Wrote whisk.yaml, .gitignore (.env*).\n") || !strings.HasSuffix(got, "App not created (--no-create); run whisk apps create crm when ready.\nNext: whisk doctor, then whisk deploy.\n") {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if got := initReport(nil, []string{"whisk.yaml"}, host, nil, true, binding, "crm"); got != "Kept whisk.yaml.\nRead Procfile.\nTo do: set STRIPE_KEY\nBound to acme/crm.\nNext: whisk doctor, then whisk deploy.\n" {
		t.Errorf("%q", got)
	}
	app := &createdApp{OrgSlug: "acme"}
	app.Slug, app.Hostname = "crm", "crm--acme.whisk.page"
	app.Warnings = []api.Warning{{Code: "W1", Message: "msg", Fix: "fix it"}}
	if got := initReport([]string{"whisk.yaml"}, nil, hostfiles.Found{}, app, true, binding, "crm"); got != "Wrote whisk.yaml.\nCreated app acme/crm: https://crm--acme.whisk.page\nW1: msg\n  fix it\nNext: whisk doctor, then whisk deploy.\n" {
		t.Errorf("%q", got)
	}
}

func TestNamesList(t *testing.T) {
	if got := namesList([]string{"a", "b"}); got != "a, b" {
		t.Fatal(got)
	}
	if got := namesList([]string{"a", "b", "c", "d", "e", "f", "g"}); got != "a, b, c, d, e and 2 more" {
		t.Fatal(got)
	}
}
