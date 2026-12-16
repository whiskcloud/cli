package whisk

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/output"
	rules "github.com/whisk-run/contract/doctor"
)

func values(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(stdout))
	var out []map[string]any
	for {
		var v map[string]any
		err := dec.Decode(&v)
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("stdout is not JSON values: %v\n%s", err, stdout)
		}
		out = append(out, v)
	}
}

func TestValues(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{`{"a":1}` + "\n", 1},
		{`{"a":1}` + "\n" + `{"error":{}}` + "\n", 2},
	}
	for _, c := range cases {
		if got := len(values(t, c.in)); got != c.want {
			t.Errorf("%q: %d values, want %d", c.in, got, c.want)
		}
	}
}

func TestDoctorOutcome(t *testing.T) {
	failing := doctor.Report{Errors: 2, Warnings: 1, Findings: []doctor.Finding{{Rule: "W001", Level: rules.Error, Message: "m", Fix: "f"}}}
	for _, json := range []bool{true, false} {
		v := doctorOutcome(failing, json)
		e := v.Err
		if v.Passed || e == nil || e.Code != "DOCTOR_FAILED" || e.Message != "2 error(s) must be fixed before deploying." || e.Docs != "https://skill.whisk.run/errors/DOCTOR_FAILED" ||
			output.ExitCode(e) != 3 || len(e.Details["findings"].([]doctor.Finding)) != 1 || e.Details["ok"] != false || e.Details["errors"] != 2 {
			t.Fatalf("json=%v: %+v", json, v)
		}
		if v.PrintReport == json {
			t.Errorf("the human report is printed only when not JSON: json=%v print=%v", json, v.PrintReport)
		}
	}
	for _, rep := range []doctor.Report{{}, {Warnings: 3, Plan: "business"}} {
		v := doctorOutcome(rep, false)
		if !v.Passed || v.Err != nil || v.PrintReport || v.Result["ok"] != true {
			t.Errorf("%+v: %+v", rep, v)
		}
	}
}

func TestDoctorResult(t *testing.T) {
	bare := doctorResult(doctor.Report{})
	for _, k := range []string{"findings", "fixed", "skipped"} {
		if bare[k] == nil {
			t.Errorf("%s should be an empty list, not null", k)
		}
	}
	if _, has := bare["plan"]; has {
		t.Error("no plan was named")
	}
	if _, has := bare["other_apps"]; has {
		t.Error("no other apps were named")
	}
	full := doctorResult(doctor.Report{Plan: "business", OtherApps: &doctor.OtherApps{}, Fixed: []string{"a"}})
	if full["plan"] != "business" || full["other_apps"] == nil || len(full["fixed"].([]string)) != 1 {
		t.Errorf("%v", full)
	}
}

func TestDoctorTarget(t *testing.T) {
	for _, c := range []struct {
		name                         string
		boundOrg, boundApp, org, app string
		wantOrg, wantApp             string
		platform                     bool
		bound                        bool
	}{
		{"the binding", "acme", "crm", "", "", "acme", "crm", true, true},
		{"flags beat the binding", "acme", "crm", "other", "shop", "other", "shop", true, true},
		{"one flag is not enough", "acme", "crm", "other", "", "acme", "crm", true, true},
		{"flags with no binding", "", "", "other", "shop", "other", "shop", true, false},
		{"neither", "", "", "", "", "", "", false, false},
		{"an org flag alone", "", "", "other", "", "", "", false, false},
	} {
		org, app := doctorTarget(c.boundOrg, c.boundApp, c.org, c.app)
		if org != c.wantOrg || app != c.wantApp || doctorAsksPlatform(c.bound, c.org, c.app) != c.platform {
			t.Errorf("%s: %s/%s", c.name, org, app)
		}
	}
}

func TestWithInitResult(t *testing.T) {
	result := map[string]any{"created": false, "wrote": []string{"whisk.yaml"}}
	auth := &output.Error{Code: "AUTH_REQUIRED", Message: "Sign in.", Fix: "Run whisk login.", Docs: "d", Details: map[string]any{"why": "none"}, Status: 401, Exit: 4}
	got := withInitResult(auth, result)
	var e *output.Error
	if !errors.As(got, &e) || e.Code != "AUTH_REQUIRED" || e.Message != "Sign in." || e.Fix != "Run whisk login." || e.Docs != "d" || e.Status != 401 || e.Exit != 4 ||
		e.Details["why"] != "none" || e.Details["init"] == nil || output.ExitCode(e) != 4 {
		t.Errorf("%+v", got)
	}
	if auth.Details["init"] != nil {
		t.Errorf("the original error was changed: %v", auth.Details)
	}
	for _, in := range []error{errors.New("could not write"), &output.Error{Code: "X", Message: "m"}} {
		var e *output.Error
		if got := withInitResult(in, result); !errors.As(got, &e) || e.Details["init"] == nil {
			t.Errorf("%v: %+v", in, got)
		}
	}
	var plain *output.Error
	if !errors.As(withInitResult(errors.New("could not write"), result), &plain) || plain.Code != "CLI_ERROR" || plain.Message != "could not write" || plain.Fix != "The files are written; fix what the message names and run whisk init again, which keeps them." {
		t.Errorf("%+v", plain)
	}
}
