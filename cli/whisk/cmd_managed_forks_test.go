package whisk

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestForkWords(t *testing.T) {
	fork := func(release, newest int, changed bool) *api.AppFork {
		return &api.AppFork{Product: "crm", Name: "CRM", Branch: "upstream", Release: release, Newest: newest, Behind: max(0, newest-release), Changed: changed, Channel: "fast"}
	}
	versioned := func(release, newest int, held, latest string) *api.AppFork {
		f := fork(release, newest, false)
		f.Version, f.NewestVersion = held, latest
		return f
	}
	for _, c := range []struct {
		name   string
		f      *api.AppFork
		text   string
		next   string
		row    []string
		status string
	}{
		{"the newest as Whisk made it", fork(3, 3, false), "release 3, the newest, as Whisk made it", "",
			[]string{"crm-2", "crm", "3", "3", "as released", "fast", "running, fork"}, "running, fork"},
		{"an older release as Whisk made it", fork(2, 3, false), "release 2 as Whisk made it, 1 behind release 3", "whisk managed update crm-2 moves it to release 3",
			[]string{"crm-2", "crm", "2", "3", "as released", "fast", "running, fork, 1 behind"}, "running, fork, 1 behind"},
		{"the newest with the business's changes", fork(3, 3, true), "release 3, the newest, with changes of its own", "",
			[]string{"crm-2", "crm", "3", "3", "changed", "fast", "running, fork"}, "running, fork"},
		{"changed and behind", fork(1, 3, true), "release 1 with changes of its own, 2 behind release 3",
			"whisk managed merge in a checkout of its code brings release 3 in, naming each change of the business's it meets, and whisk deploy puts it live",
			[]string{"crm-2", "crm", "1", "3", "changed", "fast", "running, fork, 2 behind"}, "running, fork, 2 behind"},
		{"a history of its own", fork(0, 3, true), "code of its own that holds none of its releases",
			"git fetch whisk, then git merge whisk/upstream, brings release 3 into its code, and whisk deploy puts it live",
			[]string{"crm-2", "crm", "-", "3", "changed", "fast", "running, fork, 3 behind"}, "running, fork, 3 behind"},
		{"no code yet", fork(0, 3, false), "no code of its own yet", "whisk managed update crm-2 moves it to release 3",
			[]string{"crm-2", "crm", "-", "3", "-", "fast", "running, fork, 3 behind"}, "running, fork, 3 behind"},
		{"releases by version", versioned(15, 16, "1.15.0", "1.15.1"), "release 1.15.0 as Whisk made it, 1 behind release 1.15.1", "whisk managed update crm-2 moves it to release 1.15.1",
			[]string{"crm-2", "crm", "1.15.0", "1.15.1", "as released", "fast", "running, fork, 1 behind"}, "running, fork, 1 behind"},
	} {
		a := api.App{Slug: "crm-2", Status: "running", Fork: c.f}
		if got := forkText(c.f); got != c.text {
			t.Errorf("%s: forkText = %q, want %q", c.name, got, c.text)
		}
		if got := forkNext(a.Slug, c.f); got != c.next {
			t.Errorf("%s: forkNext = %q, want %q", c.name, got, c.next)
		}
		if got := forkRow(a); !slices.Equal(got, c.row) {
			t.Errorf("%s: forkRow = %v, want %v", c.name, got, c.row)
		}
		if got := appStatusText(a); got != c.status {
			t.Errorf("%s: appStatusText = %q, want %q", c.name, got, c.status)
		}
		lines := forkLines(a)
		want := []string{"follows CRM (crm): " + c.text, "its releases arrive on the branch upstream, which only Whisk moves"}
		if c.next != "" {
			want = append(want, c.next)
		}
		if !slices.Equal(lines, want) {
			t.Errorf("%s: forkLines = %v, want %v", c.name, lines, want)
		}
	}
	if got := forkLines(api.App{Slug: "shop"}); got != nil {
		t.Errorf("forkLines for an app that follows nothing = %v", got)
	}
	if got := forkRow(api.App{Slug: "crm", Status: "running"}); !slices.Equal(got, []string{"crm", "-", "-", "-", "-", "-", "running"}) {
		t.Errorf("forkRow without the fork = %v", got)
	}
}

func TestProductsTable(t *testing.T) {
	managed := api.ManagedProduct{Slug: "erp-link", Name: "ERP link", Available: true}
	forks := api.ManagedProduct{Slug: "crm", Name: "CRM", Kind: api.ProductForks, Available: true}

	header, rows := productsTable([]api.ManagedProduct{managed})
	if slices.Contains(header, "KIND") || len(rows[0]) != len(header) {
		t.Errorf("managed products alone: %v %v", header, rows)
	}
	if got := addHints([]api.ManagedProduct{managed}); len(got) != 1 || !strings.Contains(got[0], "--link <role>=<app>") {
		t.Errorf("hints for managed products alone = %v", got)
	}

	header, rows = productsTable([]api.ManagedProduct{managed, forks})
	if header[2] != "KIND" || rows[0][2] != "run by Whisk" || rows[1][2] != "your own code" || len(rows[1]) != len(header) {
		t.Errorf("with a forks product: %v %v", header, rows)
	}
	if got := addHints([]api.ManagedProduct{managed, forks}); len(got) != 2 || got[1] != "Add one that is your own code with: whisk managed add <product>" {
		t.Errorf("hints with a forks product = %v", got)
	}
	if got := addHints([]api.ManagedProduct{forks}); len(got) != 1 || !strings.HasSuffix(got[0], "whisk managed add <product>") {
		t.Errorf("hints for forks products alone = %v", got)
	}
	if got := addHints(nil); len(got) != 0 {
		t.Errorf("hints with no products = %v", got)
	}
}

func TestUpdateLine(t *testing.T) {
	fork := &api.AppFork{Product: "crm", Name: "CRM", Branch: "upstream", Release: 3, Newest: 3}
	changed := &api.AppFork{Product: "crm", Name: "CRM", Branch: "upstream", Release: 3, Newest: 3, Changed: true}
	deploy := &api.Deploy{ID: "d_1"}
	for _, c := range []struct {
		name string
		u    api.ForkUpdate
		want string
	}{
		{"the code moved", api.ForkUpdate{App: api.App{Slug: "crm", Fork: fork}, Deploy: deploy, Updated: true}, "Moved acme/crm to CRM release 3."},
		{"already the newest", api.ForkUpdate{App: api.App{Slug: "crm", Fork: fork}, Deploy: deploy}, "acme/crm already holds CRM release 3, the newest."},
		{"the newest with changes", api.ForkUpdate{App: api.App{Slug: "crm", Fork: changed}}, "acme/crm holds CRM release 3, the newest, with changes of its own, so there is nothing to take."},
		{"moved, the fork not described", api.ForkUpdate{App: api.App{Slug: "crm"}, Deploy: deploy, Updated: true}, "Moved acme/crm to its product's newest release."},
		{"nothing, the fork not described", api.ForkUpdate{App: api.App{Slug: "crm"}}, "acme/crm has nothing to take."},
	} {
		if got := updateLine("acme", c.u); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAddedLines(t *testing.T) {
	deploying := "It is deploying the newest release now; whisk status --app erp shows when it is live."
	for _, c := range []struct {
		name string
		a    api.App
		want []string
	}{
		{"a fork", api.App{Slug: "erp", Fork: &api.AppFork{Name: "CRM", Branch: "upstream"}},
			[]string{"Added CRM to acme as erp.", deploying,
				"Its code is the business's own: whisk clone acme/erp brings it here, and whisk deploy puts a change live.",
				"New releases of CRM arrive on its branch upstream, which only Whisk moves; whisk managed update erp takes one while the code is unchanged, and whisk managed merge brings one into changed code."}},
		{"a copy the answer does not describe", api.App{Slug: "erp"}, []string{"Added erp-link to acme as erp.", deploying}},
	} {
		if got := addedLines("acme", "erp-link", c.a); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

type forkState struct {
	release     int
	changed     bool
	update      string
	blocked     bool
	adds        []map[string]any
	updates     int
	suggestions []map[string]any
}

func (st *forkState) app() map[string]any {
	return map[string]any{"id": "app_crm", "org_id": "org_acme", "slug": "crm", "name": "CRM", "hostname": "crm.acme.whisk.page", "url": "https://crm.acme.whisk.page",
		"status": "running", "state": "running", "region": "nz", "git_url": "https://git.whisk.run/org_acme/app_crm.git", "unset_secrets": []any{}, "created_at": "2026-11-10T00:00:00Z",
		"fork": map[string]any{"product": "crm", "name": "CRM", "branch": "upstream", "release": st.release, "newest": 3, "behind": 3 - st.release, "changed": st.changed}}
}

func forkAPI(t *testing.T, st *forkState) *httptest.Server {
	mux := http.NewServeMux()
	deploy := func(status string) map[string]any {
		return map[string]any{"id": "d_up", "app_id": "app_crm", "environment": "production", "commit_sha": "abc1234abc", "branch": "main", "status": status,
			"phases": []map[string]any{{"phase": status, "at": "2026-11-10T10:00:00Z"}}, "created_at": "2026-11-10T10:00:00Z"}
	}
	mux.HandleFunc("GET /v1/orgs/acme/managed", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"products": []any{
				map[string]any{"slug": "crm", "name": "CRM", "kind": "forks", "variants": []any{}, "settings": []any{}, "links": []any{}, "available": true},
				map[string]any{"slug": "erp-link", "name": "ERP link", "kind": "managed", "variants": []any{}, "settings": []any{}, "links": []any{"shop"}, "month_cents": 4900, "available": true},
			},
			"forks": []any{st.app()},
		})
	})
	mux.HandleFunc("POST /v1/orgs/acme/managed", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.adds = append(st.adds, body)
		writeJSON(w, 201, st.app())
	})
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, st.app()) })
	mux.HandleFunc("GET /v1/orgs/acme/apps", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"next_cursor": "", "items": []any{st.app()}})
	})
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/fork/update", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") == "" {
			t.Errorf("POST fork/update without Idempotency-Key")
		}
		st.updates++
		switch st.update {
		case "forward":
			st.release = 3
			writeJSON(w, 202, map[string]any{"app": st.app(), "deploy": deploy("queued"), "updated": true})
		case "current":
			writeJSON(w, 200, map[string]any{"app": st.app(), "deploy": deploy("live"), "updated": false})
		case "none":
			writeJSON(w, 200, map[string]any{"app": st.app(), "updated": false})
		default:
			writeJSON(w, 409, map[string]any{"error": map[string]any{"code": "FORK_CHANGED", "message": "crm has changes of its own since CRM release 2, so Whisk does not move its code to release 3.",
				"fix":     "Run whisk managed merge in a checkout of crm's code, which brings the release in and names each change of the business's it meets (or git fetch whisk, git merge whisk/upstream), settle any conflicts, run the tests, then whisk deploy.",
				"details": map[string]any{"app": "crm", "product": "crm", "release": 2, "newest": 3}}})
		}
	})
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/fork/suggestions", func(w http.ResponseWriter, r *http.Request) {
		list := st.suggestions
		if list == nil {
			list = []map[string]any{}
		}
		writeJSON(w, 200, map[string]any{"suggestions": list})
	})
	mux.HandleFunc("POST /v1/orgs/acme/apps/shop/fork/update", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 400, map[string]any{"error": map[string]any{"code": "INVALID_REQUEST", "message": "shop does not follow one of Whisk's products.",
			"fix": "Deploy it as any app of your own, with whisk deploy.", "details": map[string]any{"app": "shop"}}})
	})
	changes := []any{
		map[string]any{"kind": "data", "name": "rows:notes", "environment": "production", "hash": "sha256:r3", "recipe_changed": false, "new_operations": []any{}, "change": "1 row of notes is removed."},
		map[string]any{"kind": "data", "name": "column:notes.body:changed", "environment": "production", "hash": "sha256:r3", "recipe_changed": false, "new_operations": []any{}, "change": "2 rows of notes have a different value in body."},
	}
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/deploys/d_up", func(w http.ResponseWriter, r *http.Request) {
		d := deploy("blocked")
		d["grants_needed"] = changes
		d["rehearsal"] = map[string]any{"status": "changed", "release": 3, "from_release": 2, "tables": 4, "rows": 120, "bytes": 8192, "truncated": false,
			"changes": []any{"1 row of notes is removed.", "2 rows of notes have a different value in body."}, "report": []any{},
			"copy": "app_crm_restore_1700000000", "kept_until": "2026-11-11T09:00:00Z", "started_at": "2026-11-10T10:00:01Z", "ended_at": "2026-11-10T10:00:03Z"}
		writeJSON(w, 200, d)
	})
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/deploys/d_up/events", func(w http.ResponseWriter, r *http.Request) {
		if st.blocked {
			sse(w,
				map[string]any{"deploy_id": "d_up", "status": "rehearsing", "phase": map[string]any{"phase": "rehearsing", "at": "2026-11-10T10:00:01Z"}, "done": false},
				map[string]any{"deploy_id": "d_up", "status": "blocked", "phase": map[string]any{"phase": "blocked", "at": "2026-11-10T10:00:03Z"}, "done": true,
					"error": map[string]any{"code": "GRANT_NEEDED", "message": "This deploy waits for an owner or admin to approve what the update does to the data people entered.",
						"fix": "Ask an owner or admin to approve it.", "details": map[string]any{"grants": changes, "unset_secrets": []any{}}}},
			)
			return
		}
		sse(w,
			map[string]any{"deploy_id": "d_up", "status": "starting", "phase": map[string]any{"phase": "starting", "at": "2026-11-10T10:00:01Z"}, "done": false},
			map[string]any{"deploy_id": "d_up", "status": "live", "phase": map[string]any{"phase": "live", "at": "2026-11-10T10:00:04Z"}, "done": true, "url": "https://crm.acme.whisk.page", "unset_secrets": []string{}},
		)
	})
	return httptest.NewServer(mux)
}

func TestForkUpdateOutcome(t *testing.T) {
	fork := &api.AppFork{Name: "CRM", Release: 3, Newest: 3}
	app := apitypes.App{Slug: "crm", Fork: fork}
	deploy := &apitypes.Deploy{ID: "d_up", Status: "queued", CommitSHA: "abc1234abc", Environment: "production"}
	cases := []struct {
		name   string
		u      api.ForkUpdate
		noWait bool
		result map[string]any
		lines  []string
		follow bool
	}{
		{"forward, followed", api.ForkUpdate{App: app, Deploy: deploy, Updated: true}, false,
			map[string]any{"updated": true, "fork": fork}, []string{"Moved acme/crm to CRM release 3."}, true},
		{"forward, no wait", api.ForkUpdate{App: app, Deploy: deploy, Updated: true}, true,
			map[string]any{"org": "acme", "app": app, "updated": true, "deploy_id": "d_up", "status": deploy.Status, "commit_sha": "abc1234abc", "environment": "production"},
			[]string{"Moved acme/crm to CRM release 3.", "Follow its deploy with: whisk deploys info d_up"}, false},
		{"already current, followed", api.ForkUpdate{App: app, Deploy: deploy}, false,
			map[string]any{"updated": false, "fork": fork}, []string{"acme/crm already holds CRM release 3, the newest."}, true},
		{"already current, no wait", api.ForkUpdate{App: app, Deploy: deploy}, true,
			map[string]any{"org": "acme", "app": app, "updated": false, "deploy_id": "d_up", "status": deploy.Status, "commit_sha": "abc1234abc", "environment": "production"},
			[]string{"acme/crm already holds CRM release 3, the newest.", "Follow its deploy with: whisk deploys info d_up"}, false},
		{"nothing to take", api.ForkUpdate{App: app}, false,
			map[string]any{"org": "acme", "app": app, "updated": false}, []string{"acme/crm holds CRM release 3, the newest, with changes of its own, so there is nothing to take."}, false},
		{"nothing to take, no wait", api.ForkUpdate{App: app}, true,
			map[string]any{"org": "acme", "app": app, "updated": false}, []string{"acme/crm holds CRM release 3, the newest, with changes of its own, so there is nothing to take."}, false},
	}
	for _, c := range cases {
		result, lines, follow := forkUpdateOutcome("acme", c.u, c.noWait)
		if !reflect.DeepEqual(result, c.result) || !slices.Equal(lines, c.lines) || follow != c.follow {
			t.Errorf("%s:\ngot  %v %q %v\nwant %v %q %v", c.name, result, lines, follow, c.result, c.lines, c.follow)
		}
	}
}

func TestRehearsalLines(t *testing.T) {
	if got := rehearsalLines(time.Local, nil); got != nil {
		t.Errorf("no rehearsal = %v", got)
	}
	clean := rehearsalLines(time.Local, &apitypes.Rehearsal{Status: apitypes.RehearsalClean, Release: 2, FromRelease: 1, Tables: 3, Rows: 9, Changes: []string{}})
	if !slices.Equal(clean, []string{"rehearsal clean: release 2 from 1, a copy of 3 tables and 9 rows"}) {
		t.Errorf("a clean rehearsal = %q", clean)
	}
	failed := rehearsalLines(time.Local, &apitypes.Rehearsal{Status: apitypes.RehearsalFailed, Release: 4})
	if !slices.Equal(failed, []string{"rehearsal failed: release 4"}) {
		t.Errorf("a failed rehearsal = %q", failed)
	}
}
