package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

type fakeGit struct {
	repo         bool
	dirty        []string
	sha          string
	branch       string
	remoteURL    string
	push         gitcmd.Result
	pushSchannel *gitcmd.Result
	pushTrace    string
	calls        [][]string
	envs         [][]string
}

func (f *fakeGit) Run(ctx context.Context, dir string, env []string, args ...string) (gitcmd.Result, error) {
	f.calls = append(f.calls, args)
	f.envs = append(f.envs, env)
	sub := args
	for len(sub) >= 2 && sub[0] == "-c" {
		sub = sub[2:]
	}
	ok := gitcmd.Result{}
	fail := gitcmd.Result{ExitCode: 1}
	switch strings.Join(sub, " ") {
	case "rev-parse --show-toplevel":
		if f.repo {
			return gitcmd.Result{Stdout: dir + "\n"}, nil
		}
		return gitcmd.Result{ExitCode: 128, Stderr: "fatal: not a git repository"}, nil
	case "init --quiet":
		f.repo = true
		return ok, nil
	case "status --porcelain --untracked-files=all":
		lines := make([]string, len(f.dirty))
		for i, p := range f.dirty {
			lines[i] = "?? " + p
		}
		return gitcmd.Result{Stdout: strings.Join(lines, "\n")}, nil
	case "add --all -- :(top) :(top,exclude,glob)**/.whisk/dev/**":
		return ok, nil
	case "config user.email":
		return fail, nil
	case "commit --quiet -m whisk deploy", "commit --quiet -m Add a CSV export to the jobs page":
		f.dirty = nil
		return ok, nil
	case "rev-parse --verify --quiet HEAD":
		if f.sha == "" {
			return fail, nil
		}
		return gitcmd.Result{Stdout: f.sha + "\n"}, nil
	case "symbolic-ref --short --quiet HEAD":
		if f.branch == "" {
			return fail, nil
		}
		return gitcmd.Result{Stdout: f.branch + "\n"}, nil
	case "remote get-url whisk":
		if f.remoteURL == "" {
			return gitcmd.Result{ExitCode: 2, Stderr: "error: No such remote 'whisk'"}, nil
		}
		return gitcmd.Result{Stdout: f.remoteURL + "\n"}, nil
	}
	switch {
	case len(sub) >= 3 && sub[0] == "remote" && (sub[1] == "add" || sub[1] == "set-url"):
		f.remoteURL = sub[3]
		return ok, nil
	case len(sub) >= 1 && sub[0] == "push":
		for _, kv := range env {
			if path, ok := strings.CutPrefix(kv, "GIT_TRACE_CURL="); ok && f.pushTrace != "" {
				os.WriteFile(path, []byte(f.pushTrace), 0o600)
			}
		}
		if f.pushSchannel != nil && strings.Contains(strings.Join(args, " "), "http.sslBackend=schannel") {
			return *f.pushSchannel, nil
		}
		return f.push, nil
	}
	return gitcmd.Result{ExitCode: 1, Stderr: "fake git: unexpected " + strings.Join(args, " ")}, nil
}

func (f *fakeGit) ran(sub string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(strings.Join(c, " "), sub) {
			return true
		}
		args := c
		for len(args) >= 2 && args[0] == "-c" {
			args = args[2:]
		}
		if strings.HasPrefix(strings.Join(args, " "), sub) {
			return true
		}
	}
	return false
}

type remoteState struct {
	unset       []string
	scanPolls   int
	deploys     []map[string]any
	posted      []map[string]any
	putGrants   []map[string]any
	declared    []map[string]any
	setValues   []map[string]any
	invited     []map[string]any
	deletedSecs []string
	failGets    int
	events      []map[string]any
	previews    []string
	fork        map[string]any
	rolledData  []map[string]any
}

func sse(w http.ResponseWriter, events ...map[string]any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	f, _ := w.(http.Flusher)
	for _, ev := range events {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if f != nil {
			f.Flush()
		}
	}
}

func remoteAPI(t *testing.T, st *remoteState) *httptest.Server {
	mux := http.NewServeMux()
	deploy := func(id, status, sha string, extra map[string]any) map[string]any {
		d := map[string]any{"id": id, "app_id": "a1", "environment": "production", "build_id": "b1", "commit_sha": sha, "branch": "main", "status": status,
			"phases": []map[string]any{{"phase": "queued", "at": "2026-09-08T10:00:00Z"}}, "triggered_by": "agent:t1", "triggered_by_label": "Claude Code for Ana", "created_at": "2026-09-08T10:00:00Z"}
		for k, v := range extra {
			d[k] = v
		}
		return d
	}
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer whsk_agent_test" {
				writeJSON(w, 401, map[string]any{"error": map[string]any{"code": "AUTH_REQUIRED", "message": "no token", "fix": "login"}})
				return
			}
			if missingKey(r) {
				t.Errorf("%s %s without Idempotency-Key", r.Method, r.URL.Path)
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm", auth(func(w http.ResponseWriter, r *http.Request) {
		app := map[string]any{"id": "a1", "org_id": "01J", "slug": "crm", "hostname": "crm--acme.whisk.page", "url": "https://crm--acme.whisk.page", "state": "running", "status": "active", "region": "eu",
			"git_url": "https://git.whisk.run/01J/a1.git", "current_deploy_id": "d-live", "unset_secrets": st.unset, "created_at": "2026-09-07T00:00:00Z"}
		if st.fork != nil {
			app["fork"] = st.fork
		}
		writeJSON(w, 200, app)
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/deploys", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": st.deploys, "next_cursor": ""})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/validate", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"valid": true, "problems": []any{}, "plan": "free", "unavailable": []string{}})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/deploys/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		switch id {
		case "d-live":
			writeJSON(w, 200, deploy(id, "live", "abc1234abc", nil))
		case "d-fail":
			st.failGets++
			if st.failGets == 1 {
				writeJSON(w, 200, deploy(id, "building", "abc1234abc", nil))
				return
			}
			writeJSON(w, 200, deploy(id, "failed", "abc1234abc", map[string]any{"error": map[string]any{"code": "BUILD_FAILED", "message": "The build failed at step 5 of 9 (npm ci).", "fix": "Read the log excerpt, fix the cause, and run whisk deploy again.", "docs": "https://skill.whisk.run/errors/BUILD_FAILED", "details": map[string]any{"build_id": "b1", "step": "npm ci"}}}))
		case "d-new", "d-rb", "d-polled":
			writeJSON(w, 200, deploy(id, "queued", "abc1234abc", nil))
		case "d-preview":
			writeJSON(w, 200, deploy(id, "queued", "abc1234abc", map[string]any{"environment": "preview:feature-x", "branch": "feature-x"}))
		case "d-rbd":
			writeJSON(w, 200, deploy(id, "live", "abc1234abc", map[string]any{"data": map[string]any{"state": "restored", "from_deploy": "d-mig", "point_at": "2026-09-08T09:00:00Z",
				"instant": true, "aside": "app_a1_pre_1788858000", "kept_until": "2026-09-15T10:00:09Z", "started_at": "2026-09-08T10:00:00Z", "ended_at": "2026-09-08T10:00:09Z"}}))
		default:
			writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": "That deploy does not exist.", "fix": "whisk deploys list"}})
		}
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/previews", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.previews = append(st.previews, body["branch"])
		if body["branch"] == "too-many" {
			writeJSON(w, 402, map[string]any{"error": map[string]any{"code": "PLAN_LIMIT_PREVIEWS", "message": "crm already has 1 preview, the most the Free plan allows for one app.", "fix": "Remove one with whisk envs delete preview:<branch>.", "details": map[string]any{"limit": 1, "plan": "free", "previews": []string{"preview:feature-x"}}}})
			return
		}
		writeJSON(w, 202, map[string]any{
			"environment": map[string]any{"id": "e2", "app_id": "a1", "name": "preview:" + body["branch"], "hostname": "crm--acme--" + body["branch"] + ".whisk.page", "url": "https://crm--acme--" + body["branch"] + ".whisk.page", "status": "active", "created_at": "2026-09-08T00:00:00Z"},
			"deploy":      deploy("d-preview", "queued", "abc1234abc", map[string]any{"environment": "preview:" + body["branch"], "branch": body["branch"]}),
		})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/deploys/{id}/events", auth(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		switch id {
		case "d-new", "d-rb":
			sse(w,
				map[string]any{"deploy_id": id, "status": "starting", "phase": map[string]any{"phase": "starting", "at": "2026-09-08T10:00:01Z"}, "done": false},
				map[string]any{"deploy_id": id, "status": "health_checking", "phase": map[string]any{"phase": "health_checking", "at": "2026-09-08T10:00:05Z"}, "done": false},
				map[string]any{"deploy_id": id, "status": "live", "phase": map[string]any{"phase": "live", "at": "2026-09-08T10:00:09Z"}, "done": true, "url": "https://crm--acme.whisk.page", "unset_secrets": st.unset, "start_ms": 7312},
			)
		case "d-preview":
			sse(w, map[string]any{"deploy_id": id, "status": "live", "phase": map[string]any{"phase": "live", "at": "2026-09-08T10:00:09Z"}, "done": true, "url": "https://crm--acme--feature-x.whisk.page", "unset_secrets": []string{}})
		case "d-rbd":
			sse(w,
				map[string]any{"deploy_id": id, "status": "restoring", "phase": map[string]any{"phase": "restoring", "at": "2026-09-08T10:00:01Z", "detail": "holding the app's requests while the version before it takes over with the data put back"}, "done": false},
				map[string]any{"deploy_id": id, "status": "live", "phase": map[string]any{"phase": "live", "at": "2026-09-08T10:00:09Z"}, "done": true, "url": "https://crm--acme.whisk.page", "unset_secrets": []string{}},
			)
		case "d-old":
			sse(w, map[string]any{"deploy_id": id, "status": "superseded", "phase": map[string]any{"phase": "superseded", "at": "2026-09-08T10:00:03Z"}, "done": true})
		case "d-fail":
			sse(w,
				map[string]any{"deploy_id": id, "status": "building", "phase": map[string]any{"phase": "building", "at": "2026-09-08T10:00:01Z"}, "done": false},
				map[string]any{"deploy_id": id, "status": "failed", "phase": map[string]any{"phase": "failed", "at": "2026-09-08T10:00:20Z", "detail": "npm ci"}, "done": true,
					"error": map[string]any{"code": "BUILD_FAILED", "message": "The build failed at step 5 of 9 (npm ci).", "fix": "Read the log excerpt, fix the cause, and run whisk deploy again.", "docs": "https://skill.whisk.run/errors/BUILD_FAILED", "details": map[string]any{"build_id": "b1", "step": "npm ci"}}},
			)
		default:
			writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": "no", "fix": "no"}})
		}
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/builds/b1/log", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		for i := 1; i <= 50; i++ {
			fmt.Fprintf(w, "line %d\n", i)
		}
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/deploys", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.posted = append(st.posted, body)
		writeJSON(w, 202, deploy("d-rb", "queued", "abc1234abc", map[string]any{"previous_deploy_id": "d-live"}))
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/rollback-with-data", auth(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.rolledData = append(st.rolledData, body)
		writeJSON(w, 202, deploy("d-rbd", "queued", "abc1234abc", map[string]any{"previous_deploy_id": "d-live", "data": map[string]any{"state": "waiting",
			"from_deploy": "d-mig", "point_at": "2026-09-08T09:00:00Z", "instant": false, "started_at": "2026-09-08T10:00:00Z"}}))
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/events", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.events = append(st.events, body)
		writeJSON(w, 202, map[string]any{"id": fmt.Sprintf("ev-%d", len(st.events))})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/deploys/{id}/cancel", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, deploy(r.PathValue("id"), "cancelled", "abc1234abc", nil))
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/environments", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []map[string]any{{"id": "e1", "name": "production", "hostname": "crm--acme.whisk.page", "url": "https://crm--acme.whisk.page", "has_database": true, "created_at": "2026-09-07T00:00:00Z"},
			{"id": "e2", "name": "preview:feature-x", "hostname": "crm--acme--feature-x.whisk.page", "url": "https://crm--acme--feature-x.whisk.page", "expires_at": "2026-09-15T00:00:00Z", "created_at": "2026-09-08T00:00:00Z"}}})
	}))
	mux.HandleFunc("DELETE /v1/orgs/acme/apps/crm/environments/{env}", auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))

	secret := map[string]any{"id": "s1", "name": "STRIPE_SECRET_KEY", "scope": "app", "app_id": "a1", "set": false, "version": 0, "previews": true, "consumers": []string{"a1"}, "created_at": "2026-09-07T00:00:00Z"}
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/secrets", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []map[string]any{secret}})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/secrets", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []map[string]any{}})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/secrets", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, has := body["value"]; has {
			t.Error("the CLI sent a secret value")
		}
		st.declared = append(st.declared, body)
		writeJSON(w, 201, map[string]any{"id": "s2", "name": body["name"], "scope": body["scope"], "app_id": body["app_id"], "set": false, "version": 0, "consumers": []string{}, "created_at": "2026-09-08T00:00:00Z"})
	}))
	mux.HandleFunc("PUT /v1/orgs/acme/secrets/{name}/value", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["name"] = r.PathValue("name")
		st.setValues = append(st.setValues, body)
		scope := "org"
		if body["app_id"] != nil {
			scope = "app"
		}
		writeJSON(w, 200, map[string]any{"id": "s3", "name": r.PathValue("name"), "scope": scope, "set": true, "version": len(st.setValues), "consumers": []string{"a1"}, "created_at": "2026-09-08T00:00:00Z"})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/secrets/{name}/versions", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("app") != "crm" {
			t.Errorf("versions without app=crm: %s", r.URL.RawQuery)
		}
		writeJSON(w, 200, map[string]any{"items": []map[string]any{{"version": 2, "length": 32, "created_by": "ana@acme.example", "created_at": "2026-09-08T00:00:00Z"}, {"version": 1, "length": 32, "created_by": "ana@acme.example", "created_at": "2026-09-07T00:00:00Z"}}})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/secrets/{name}/rollback", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["version"] != float64(1) || body["app_id"] != "crm" {
			t.Errorf("rollback body %v", body)
		}
		writeJSON(w, 200, map[string]any{"id": "s1", "name": r.PathValue("name"), "scope": "app", "set": true, "version": 3, "consumers": []string{"a1"}, "created_at": "2026-09-07T00:00:00Z"})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/secrets/{name}/share", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["app_id"] != "sales" || len(body) != 1 || r.URL.RawQuery != "" {
			t.Errorf("share body %v query %q", body, r.URL.RawQuery)
		}
		writeJSON(w, 200, map[string]any{"secret": map[string]any{"id": "s3", "name": r.PathValue("name"), "scope": "org", "set": true, "version": 1, "consumers": []string{"a1", "a2"}, "created_at": "2026-09-07T00:00:00Z"}, "apps": []string{"crm"}})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/secrets/{name}/reads", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("since") == "" || r.URL.Query().Get("app") != "crm" {
			t.Errorf("reads query %s", r.URL.RawQuery)
		}
		writeJSON(w, 200, map[string]any{"items": []map[string]any{{"version": 2, "read_by_kind": "container", "read_by_id": "c1", "read_at": "2026-09-08T09:00:00Z"}}})
	}))
	mux.HandleFunc("DELETE /v1/orgs/acme/secrets/{name}", auth(func(w http.ResponseWriter, r *http.Request) {
		st.deletedSecs = append(st.deletedSecs, r.PathValue("name")+"?"+r.URL.RawQuery)
		w.WriteHeader(204)
	}))

	domain := map[string]any{"id": "dom1", "hostname": "jobs.acme.example", "kind": "custom", "verified": false, "cert_status": "pending", "txt_record": "_whisk-verify.jobs.acme.example", "txt_value": "whisk-verify-9f3c", "cname_target": "crm--acme.whisk.page", "addresses": []string{"95.217.38.236"}, "created_at": "2026-09-08T00:00:00Z"}
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/domains", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []map[string]any{domain}})
	}))
	orgDomain := map[string]any{"id": "od1", "domain": "acme.example", "verified": false, "txt_record": "_whisk-verify.acme.example", "txt_value": "whisk-verify-77aa", "cname_record": "*.acme.example", "cname_target": "domains.whisk.page", "addresses": []string{"95.217.38.236"}, "apps": []any{}, "created_at": "2026-10-02T00:00:00Z"}
	mux.HandleFunc("GET /v1/orgs/acme/domains", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []map[string]any{orgDomain}})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/domains", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["domain"] != "acme.example" {
			t.Errorf("org domain body %v", body)
		}
		writeJSON(w, 201, orgDomain)
	}))
	mux.HandleFunc("POST /v1/orgs/acme/domains/od1/verify", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"id": "od1", "domain": "acme.example", "verified": true, "apps": []map[string]string{{"app": "crm", "hostname": "crm.acme.example", "url": "https://crm.acme.example"}}, "created_at": "2026-10-02T00:00:00Z"})
	}))
	mux.HandleFunc("DELETE /v1/orgs/acme/domains/od1", auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/domains", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["hostname"] != "jobs.acme.example" {
			t.Errorf("domain body %v", body)
		}
		writeJSON(w, 201, domain)
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/domains/dom1/verify", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 409, map[string]any{"error": map[string]any{"code": "DOMAIN_UNVERIFIED", "message": "The DNS records for jobs.acme.example are not in place yet.", "fix": "Add the records and verify again.", "details": map[string]any{"hostname": "jobs.acme.example", "missing": []string{"TXT"}}}})
	}))
	mux.HandleFunc("DELETE /v1/orgs/acme/apps/crm/domains/dom1", auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))

	members := []map[string]any{
		{"id": "m1", "user_id": "u1", "email": "ana@acme.example", "name": "Ana", "role": "owner", "kind": "member", "status": "active", "groups": []string{"g1"}, "created_at": "2026-09-07T00:00:00Z"},
		{"id": "m2", "user_id": "u2", "email": "bob@acme.example", "name": "Bob", "role": "developer", "kind": "member", "status": "active", "groups": []string{}, "created_at": "2026-09-07T00:00:00Z"},
	}
	mux.HandleFunc("GET /v1/orgs/acme/members", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": members})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/members", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		st.invited = append(st.invited, body)
		if body["email"] == "asked@acme.example" {
			writeJSON(w, 202, map[string]any{"request": personRequestJSON("r4", "pending", nil, nil)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": "m3", "user_id": "u3", "email": body["email"], "role": body["role"], "kind": body["kind"], "status": "invited", "groups": []string{}, "invite_url": "https://whisk.run/invite/tok123", "created_at": "2026-09-08T00:00:00Z"})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/requests/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("id") {
		case "r1":
			writeJSON(w, 200, personRequestJSON("r1", "approved", map[string]any{"id": "m3", "email": "cara@acme.example", "role": "developer", "status": "invited", "invite_url": "https://whisk.run/invite/tok123", "created_at": "2026-09-08T00:00:00Z"}, nil))
		case "r2":
			writeJSON(w, 200, personRequestJSON("r2", "declined", nil, nil))
		case "r3":
			writeJSON(w, 200, personRequestJSON("r3", "failed", nil, map[string]any{"code": "PLAN_LIMIT_MEMBERS", "message": "The Team plan allows 25 people and acme has 25.", "fix": "Upgrade the plan.", "docs": "https://skill.whisk.run/errors/PLAN_LIMIT_MEMBERS"}))
		case "r4":
			writeJSON(w, 200, personRequestJSON("r4", "pending", nil, nil))
		default:
			writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": "That request was not found.", "fix": "Check the id."}})
		}
	}))
	mux.HandleFunc("DELETE /v1/orgs/acme/members/m2", auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	mux.HandleFunc("GET /v1/orgs/acme/groups", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []map[string]any{{"id": "g1", "name": "finance", "members": []string{"u1"}, "created_at": "2026-09-07T00:00:00Z"}}})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/access", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"app_id": "a1", "grants": []map[string]any{{"subject_kind": "everyone", "audience": "team", "label": "Everyone in the org"}}})
	}))
	mux.HandleFunc("PUT /v1/orgs/acme/apps/crm/access", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		grants, _ := body["grants"].([]any)
		for _, g := range grants {
			st.putGrants = append(st.putGrants, g.(map[string]any))
		}
		writeJSON(w, 200, map[string]any{"app_id": "a1", "grants": grants})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/deploy-keys", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 201, map[string]any{"token": map[string]any{"id": "t9", "kind": "deploy", "label": "ci", "scopes": []string{"app:a1", "deploy"}, "created_at": "2026-09-08T00:00:00Z"}, "value": "whsk_deploy_ONCE", "git_url": "https://git.whisk.run/01J/a1.git"})
	}))
	finding := map[string]any{"id": "CVE-2020-8203", "aliases": []string{"GHSA-p6mc-m468-83gw"}, "package": "lodash", "ecosystem": "npm", "version": "4.17.15", "fixed": "4.17.19", "severity": "high", "where": "source", "path": "package-lock.json", "tool": "osv-scanner"}
	scan := map[string]any{"id": "ps1", "status": "done", "trigger": "deploy", "commit_sha": "abc1234def", "counts": map[string]int{"high": 1, "low": 1, "fixable": 1, "attention": 1, "not_called": 1},
		"findings": []map[string]any{finding, {"id": "CVE-2023-42366", "package": "busybox", "version": "1.35.0-r17", "severity": "low", "where": "image", "tool": "trivy", "reach": "unknown"},
			{"id": "CVE-2022-32149", "package": "golang.org/x/text", "version": "0.3.0", "fixed": "0.3.8", "severity": "high", "where": "source", "path": "go.mod", "tool": "osv-scanner", "reach": "not_called"}},
		"created_at": "2026-10-05T09:00:00Z", "finished_at": "2026-10-05T09:01:00Z"}
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/packages", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"included": true, "scan": scan})
	}))
	mux.HandleFunc("POST /v1/orgs/acme/apps/crm/packages/scan", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 202, map[string]any{"id": "ps2", "status": "queued", "trigger": "request", "counts": map[string]int{}, "created_at": "2026-10-05T10:00:00Z"})
	}))
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/packages/scans/ps2", auth(func(w http.ResponseWriter, r *http.Request) {
		st.scanPolls++
		if st.scanPolls < 2 {
			writeJSON(w, 200, map[string]any{"id": "ps2", "status": "running", "trigger": "request", "counts": map[string]int{}, "created_at": "2026-10-05T10:00:00Z"})
			return
		}
		writeJSON(w, 200, scan)
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": r.URL.Path, "fix": "check the path"}})
	})
	return httptest.NewServer(mux)
}

func boundDir(t *testing.T, api string) string {
	dir := t.TempDir()
	must(t, config.SaveBinding(dir, config.Binding{Org: "acme", App: "crm", API: api}))
	return dir
}

func runRemote(t *testing.T, dir, api string, git gitcmd.Runner, args ...string) result {
	t.Helper()
	return runRemoteOn(t, "", dir, api, git, args...)
}

func runRemoteOn(t *testing.T, goos, dir, api string, git gitcmd.Runner, args ...string) result {
	t.Helper()
	return runRemoteWith(t, goos, "", dir, api, git, args...)
}

func runRemoteWith(t *testing.T, goos, stdin, dir, api string, git gitcmd.Runner, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	env := map[string]string{"WHISK_API": api, "WHISK_TOKEN": "whsk_agent_test", "WHISK_AGENT": "claude"}
	e := Env{Stdout: &out, Stderr: &errb, Stdin: strings.NewReader(stdin), Dir: dir, ConfigDir: t.TempDir(), Store: &memStore{m: map[string]config.Credential{}}, Git: git, GOOS: goos, Getenv: func(k string) string { return env[k] }, RetryWait: func(time.Duration) {}}
	code := runAs(context.Background(), args, e)
	r := result{Code: code, Stdout: out.String(), Stderr: errb.String()}
	lines := jsonLines(r.Stdout)
	if len(lines) > 0 {
		r.JSON = lines[len(lines)-1]
	}
	return r
}

func jsonLines(s string) []map[string]any {
	var out []map[string]any
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "{") {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func pushOK(deployID string) gitcmd.Result {
	return gitcmd.Result{Stdout: "To https://git.whisk.run/01J/a1.git\n*\tmain:refs/heads/main\t[new branch]\nDone\n", Stderr: "remote: whisk: scanning 1 commit\nremote: whisk: deploy " + deployID + "\n"}
}

func TestPreviewNote(t *testing.T) {
	if previewNote("production") != "" || previewNote("") != "" {
		t.Error("production has no note")
	}
	if !strings.Contains(previewNote("preview:fix-1"), "branch fix-1; production is unchanged") {
		t.Errorf("note = %q", previewNote("preview:fix-1"))
	}
}

func TestDeployCertificateUntrusted(t *testing.T) {
	st := &remoteState{}
	srv := remoteAPI(t, st)
	defer srv.Close()
	dir := boundDir(t, srv.URL)
	untrusted := gitcmd.Result{ExitCode: 128, Stderr: "fatal: unable to access 'https://git.whisk.run/01J/a1.git/': SSL certificate problem: unable to get local issuer certificate\n"}
	newGit := func() *fakeGit {
		return &fakeGit{repo: true, sha: "abc1234abc", branch: "main", remoteURL: "https://git.whisk.run/01J/a1.git", push: untrusted}
	}

	git := newGit()
	r := runRemoteOn(t, "linux", dir, srv.URL, git, "deploy", "--force", "--json")
	if e, _ := r.JSON["error"].(map[string]any); r.Code != 1 || e["code"] != "GIT_TLS_UNTRUSTED" || git.ran("-c http.sslBackend=schannel") {
		t.Fatalf("linux does not retry with schannel: %+v", r)
	}

	git = newGit()
	ok := pushOK("d-new")
	git.pushSchannel = &ok
	r = runRemoteOn(t, "windows", dir, srv.URL, git, "deploy", "--force", "--no-wait")
	if r.Code != 0 || !strings.Contains(r.Stdout+r.Stderr, "d-new") || !strings.Contains(r.Stderr, "git config http.sslBackend schannel") {
		t.Fatalf("windows retry: %+v", r)
	}
	last := len(git.calls) - 1
	call, env := git.calls[last], git.envs[last]
	if !strings.Contains(strings.Join(call, " "), "http.sslBackend=schannel") || !strings.Contains(strings.Join(env, " "), gitcmd.TokenVar+"=") {
		t.Fatalf("schannel push: %v %v", call, env)
	}

	git = newGit()
	git.pushSchannel = &untrusted
	r = runRemoteOn(t, "windows", dir, srv.URL, git, "deploy", "--force", "--json")
	e, _ := r.JSON["error"].(map[string]any)
	if r.Code != 1 || e["code"] != "GIT_TLS_UNTRUSTED" || strings.Contains(e["fix"].(string), "sslBackend") {
		t.Fatalf("windows both fail: %+v", r)
	}
}
func TestClip(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly ten", 11, "exactly ten"},
		{"Show overdue invoices in red", 10, "Show over…"},
		{"ünïcödé wörds", 5, "ünïc…"},
	} {
		if got := clip(c.in, c.n); got != c.want {
			t.Errorf("clip(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestPlanPush(t *testing.T) {
	cases := []struct {
		env, branch, current string
		want                 pushPlan
		fails                bool
	}{
		{"", "", "main", pushPlan{"main", "main", "production"}, false},
		{"", "", "master", pushPlan{"master", "main", "production"}, false},
		{"", "", "", pushPlan{"HEAD", "main", "production"}, false},
		{"", "", "feature-x", pushPlan{"feature-x", "feature-x", "preview:feature-x"}, false},
		{"production", "", "feature-x", pushPlan{}, true},
		{"production", "feature-x", "main", pushPlan{}, true},
		{"production", "main", "feature-x", pushPlan{"main", "main", "production"}, false},
		{"production", "", "", pushPlan{"HEAD", "main", "production"}, false},
		{"preview", "", "main", pushPlan{}, true},
		{"preview", "", "", pushPlan{}, true},
		{"preview", "fix-1", "main", pushPlan{"fix-1", "fix-1", "preview:fix-1"}, false},
		{"staging", "", "main", pushPlan{}, true},
	}
	for _, c := range cases {
		got, err := planPush(c.env, c.branch, c.current)
		if e, ok := errors.AsType[*output.Error](err); ok && c.env == "production" && e.Code != "PRODUCTION_NEEDS_MAIN" {
			t.Errorf("planPush(%q,%q,%q) code %s, want PRODUCTION_NEEDS_MAIN", c.env, c.branch, c.current, e.Code)
		}
		if (err != nil) != c.fails || got != c.want {
			t.Errorf("planPush(%q,%q,%q) = %+v, %v; want %+v fails=%v", c.env, c.branch, c.current, got, err, c.want, c.fails)
		}
	}
}

func TestDashboardFrom(t *testing.T) {
	cases := map[string]string{
		"https://api.whisk.run":         "https://whisk.run",
		"https://api.whisk.run/":        "https://whisk.run",
		"https://api.staging.whisk.run": "https://staging.whisk.run",
		"http://localhost:8080":         "http://localhost:8080",
		"http://127.0.0.1:9999":         "http://127.0.0.1:9999",
	}
	for in, want := range cases {
		if got := dashboardFrom(in); got != want {
			t.Errorf("dashboardFrom(%q) = %q want %q", in, got, want)
		}
	}
}

func TestRunsOfFunction(t *testing.T) {
	runs := []api.Run{{ID: "r1", Function: "a"}, {ID: "r2", Function: "b"}, {ID: "r3", Function: "a"}}
	if got := runsOfFunction(runs, ""); len(got) != 3 {
		t.Errorf("no name keeps all: %v", got)
	}
	if got := runsOfFunction(runs, "a"); len(got) != 2 || got[0].ID != "r1" || got[1].ID != "r3" {
		t.Errorf("a: %v", got)
	}
}

func TestCronTextKeepsTheZone(t *testing.T) {
	next := time.Date(2026, 9, 29, 17, 0, 0, 0, time.UTC)
	cases := []struct {
		trigger api.Trigger
		want    string
	}{
		{api.Trigger{Cron: "*/10 5-21 * * 1-5", TZ: "Pacific/Auckland", NextRun: &next}, "*/10 5-21 * * 1-5 Pacific/Auckland (next 2026-09-30 06:00 NZDT)"},
		{api.Trigger{Cron: "0 * * * *", NextRun: &next}, "0 * * * * UTC (next 2026-09-29 17:00 UTC)"},
		{api.Trigger{Cron: "0 * * * *", TZ: "Pacific/Auckland"}, "0 * * * * Pacific/Auckland"},
		{api.Trigger{Cron: "0 * * * *", TZ: "Nowhere/Else", NextRun: &next}, "0 * * * * Nowhere/Else (next 2026-09-29 17:00Z)"},
		{api.Trigger{Cron: "*/5 * * * *", RunsAs: "0,10,20,30,40,50 * * * *", NextRun: &next}, "*/5 * * * * UTC (runs as 0,10,20,30,40,50 * * * * on this plan) (next 2026-09-29 17:00 UTC)"},
	}
	for _, c := range cases {
		if got := cronText(c.trigger, triggerZones([]api.Trigger{c.trigger})); got != c.want {
			t.Errorf("cronText = %q, want %q", got, c.want)
		}
	}
	daily := api.Trigger{Cron: "0 6 * * *", TZ: "Pacific/Auckland", NextRun: &next}
	if got := triggerText([]api.Trigger{{Event: "po.created"}, daily}, triggerZones([]api.Trigger{daily})); got != "on po.created, 0 6 * * * Pacific/Auckland (next 2026-09-30 06:00 NZDT)" {
		t.Errorf("triggerText = %q", got)
	}
}

func TestPickOrg(t *testing.T) {
	cases := []struct {
		name string
		orgs []string
		want string
		code string
	}{
		{"none", nil, "", "FORBIDDEN_ROLE"},
		{"one", []string{"acme"}, "acme", ""},
		{"several", []string{"acme", "sober"}, "", "INVALID_REQUEST"},
	}
	for _, c := range cases {
		got, err := pickOrg(c.orgs)
		code := ""
		if e, ok := errors.AsType[*output.Error](err); ok {
			code = e.Code
		}
		if got != c.want || code != c.code {
			t.Errorf("%s: %q %v, want %q %s", c.name, got, err, c.want, c.code)
		}
	}
}

func personRequestJSON(id, status string, result, refusal map[string]any) map[string]any {
	out := map[string]any{"id": id, "org": "acme", "action": "members", "summary": []string{"Invite cara@acme.example as developer"},
		"asked_by": "Claude Code", "asked_for": "ana@acme.example", "status": status, "expires_at": "2026-09-09T00:00:00Z",
		"created_at": "2026-09-08T00:00:00Z", "url": "https://whisk.run/o/acme/requests/" + id}
	if status != "pending" {
		out["decided_by"], out["decided_at"] = "ana@acme.example", "2026-09-08T00:01:00Z"
	}
	if result != nil {
		out["result"] = result
	}
	if refusal != nil {
		out["error"] = refusal
	}
	return out
}

func TestRemoteRefusalsBeforeAnyRequest(t *testing.T) {
	dir := boundDir(t, "http://127.0.0.1:1")
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"secrets", "rollback", "STRIPE_SECRET_KEY"}, "--to names the version to make current."},
		{[]string{"secrets", "share", "PROSPECT_TOKEN"}, "--from names the app that has the value."},
		{[]string{"secrets", "reads", "STRIPE_SECRET_KEY", "--since", "yesterday"}, `--since "yesterday" is not a duration or a time.`},
		{[]string{"secrets", "list", "--scope", "bogus"}, `--scope "bogus" is not a scope.`},
		{[]string{"envs", "delete", "production"}, "production cannot be deleted."},
		{[]string{"members", "invite", "eve@acme.example", "--guest"}, "A guest opens only the apps they are given"},
		{[]string{"access", "grant", "--group", "finance", "--user", "bob@acme.example"}, "Name exactly one subject."},
		{[]string{"access", "grant", "--everyone", "--audience", "nope"}, `--audience "nope" is not an audience.`},
		{[]string{"domains", "redirect", "jobs.acme.example", "other.example", "--off"}, "--off takes no target."},
	} {
		r := runRemote(t, dir, "http://127.0.0.1:1", &fakeGit{}, append(c.args, "--json")...)
		e, _ := r.JSON["error"].(map[string]any)
		if r.Code == 0 || e["code"] != "INVALID_REQUEST" || !strings.Contains(e["message"].(string), c.says) {
			t.Errorf("%v: %+v", c.args, r)
		}
	}
}

var runOperatorProgram func(context.Context, []string, Env) int

func runAs(ctx context.Context, args []string, e Env) int {
	for i, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if a == "operator" && runOperatorProgram != nil {
			return runOperatorProgram(ctx, append(append([]string{}, args[:i]...), args[i+1:]...), e)
		}
		break
	}
	return Run(ctx, args, e)
}
