package whisk

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func TestRunningExport(t *testing.T) {
	id, ok := runningExport(&api.Error{Code: "EXPORT_IN_PROGRESS", Details: map[string]any{"job_id": "01EXP"}})
	if !ok || id != "01EXP" {
		t.Errorf("runningExport = %q, %v", id, ok)
	}
	if _, ok := runningExport(&api.Error{Code: "FORBIDDEN_ROLE"}); ok {
		t.Error("a refusal for another reason was taken for a running export")
	}
	if _, ok := runningExport(errors.New("connection refused")); ok {
		t.Error("a transport error was taken for a running export")
	}
}

func TestExportFailedCarriesTheRecordedError(t *testing.T) {
	err := exportFailed(api.Export{ID: "01EXP", Status: "failed", Error: &werrors.Detail{
		Code: "EXPORT_FAILED", Message: "The export stopped at apps/notes/databases/production.dump",
		Fix: "Start the export again.", Details: map[string]any{"piece": "apps/notes/databases/production.dump"},
	}})
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != "EXPORT_FAILED" || oe.Details["piece"] == nil || oe.Details["id"] != "01EXP" {
		t.Errorf("exportFailed = %#v", err)
	}
}

func TestFollowNext(t *testing.T) {
	for _, c := range []struct {
		name, last, line string
		ended            bool
		want             followStep
	}{
		{"first", "", "export: 1 is queued", false, followStep{Say: true}},
		{"unchanged", "export: 1 is queued", "export: 1 is queued", false, followStep{}},
		{"changed", "export: 1 is queued", "export: 1 is running", false, followStep{Say: true}},
		{"finishing", "export: 1 is running", "export: 1 is done", true, followStep{Say: true, Done: true}},
		{"finished and unchanged", "export: 1 is done", "export: 1 is done", true, followStep{Done: true}},
	} {
		if got := followNext(c.last, c.line, c.ended); got != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestExportEndedAndLines(t *testing.T) {
	for s, want := range map[apitypes.ExportStatus]bool{apitypes.ExportQueued: false, apitypes.ExportRunning: false, apitypes.ExportDone: true, apitypes.ExportFailed: true, apitypes.ExportExpired: true} {
		if got := exportEnded(s); got != want {
			t.Errorf("exportEnded(%s) = %v", s, got)
		}
	}
	if got := exportFollowLine("01EXP", apitypes.ExportRunning); got != "export: 01EXP is running" {
		t.Error(got)
	}
	if got := restoreFollowLine("r9", "done"); got != "restore: r9 is done" {
		t.Error(got)
	}
}

func TestExportStart(t *testing.T) {
	running := &api.Error{Code: "EXPORT_IN_PROGRESS", Details: map[string]any{"job_id": "01RUN"}}
	other := &api.Error{Code: "FORBIDDEN_ROLE"}
	fresh := api.Export{ID: "01NEW"}
	for _, c := range []struct {
		name string
		wait bool
		err  error
		want exportStartPlan
	}{
		{"started", false, nil, exportStartPlan{Export: fresh}},
		{"started and waited", true, nil, exportStartPlan{Export: fresh}},
		{"one running, no wait", false, running, exportStartPlan{Refuse: true, Export: fresh}},
		{"one running, wait", true, running, exportStartPlan{Resumed: true, Export: api.Export{ID: "01RUN"}}},
		{"refused, wait", true, other, exportStartPlan{Refuse: true, Export: fresh}},
		{"transport", true, errors.New("down"), exportStartPlan{Refuse: true, Export: fresh}},
	} {
		if got := exportStart(c.wait, fresh, c.err); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestExportOutcomes(t *testing.T) {
	done := api.Export{ID: "1", Status: apitypes.ExportDone}
	expired := api.Export{ID: "2", Status: apitypes.ExportExpired}
	failed := api.Export{ID: "3", Status: apitypes.ExportFailed}
	for _, c := range []struct {
		name             string
		e                api.Export
		waitErr, showErr bool
	}{{"done", done, false, false}, {"expired", expired, true, false}, {"failed", failed, true, true}} {
		if _, err := exportOutcome("acme", c.e); (err != nil) != c.waitErr {
			t.Errorf("%s wait: %v", c.name, err)
		}
		if _, err := exportShowOutcome("acme", c.e); (err != nil) != c.showErr {
			t.Errorf("%s show: %v", c.name, err)
		}
	}
}

func TestExportResultAndLines(t *testing.T) {
	until := time.Date(2026, 10, 8, 12, 5, 0, 0, time.UTC)
	ready := api.Export{ID: "01DONE", Status: apitypes.ExportDone, Bytes: 2048, URL: "https://s3.example/x.tar.gz?sig", URLExpiresAt: until, ExpiresAt: until.Add(7 * 24 * time.Hour)}
	if got := exportResult("acme", ready); got["url"] != ready.URL || got["url_expires_at"] != until || got["bytes"] != int64(2048) || got["org"] != "acme" || got["status"] != apitypes.ExportDone || got["expires_at"] == nil {
		t.Errorf("ready: %v", got)
	}
	old := api.Export{ID: "01OLD", Status: apitypes.ExportExpired}
	got := exportResult("acme", old)
	for _, k := range []string{"url", "url_expires_at", "expires_at", "bytes", "contents"} {
		if _, ok := got[k]; ok {
			t.Errorf("expired result carries %s", k)
		}
	}
	noKeep := api.Export{ID: "1", Status: apitypes.ExportDone, URL: "u"}
	for _, c := range []struct {
		name string
		e    api.Export
		want []string
	}{
		{"ready", ready, []string{"Export 01DONE is ready: 2 KB, kept until 15 Oct 2026 12:05.", "https://s3.example/x.tar.gz?sig", "The link works until 12:05; whisk export show 01DONE signs a new one."}},
		{"no times", noKeep, []string{"Export 1 is ready: 0 bytes.", "u"}},
		{"expired", old, []string{"Export 01OLD is expired."}},
	} {
		if got := exportLines(c.e, time.UTC); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if exportSize(5<<20) != "5.0 MB" || exportSize(3<<30) != "3.0 GB" {
		t.Error("sizes")
	}
}
