package whisk

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/connect"
	werrors "github.com/whisk-run/contract/errors"
)

func TestGrantState(t *testing.T) {
	prod, prev := apitypes.ConnectionProduction, apitypes.ConnectionPreviews
	grant := func(env apitypes.ConnectionEnvironment, state apitypes.ConnectionState, current bool) api.ConnectionGrant {
		return api.ConnectionGrant{Environment: env, State: state, Current: current}
	}
	cases := []struct {
		name string
		c    api.Connection
		env  apitypes.ConnectionEnvironment
		want string
	}{
		{"never granted", api.Connection{}, prod, "not granted"},
		{"never granted, a deploy waits", api.Connection{Waiting: true}, prod, "waits for you"},
		{"previews never wait", api.Connection{Waiting: true}, prev, "not granted"},
		{"granted", api.Connection{Grants: []api.ConnectionGrant{grant(prod, apitypes.ConnectionActive, true)}}, prod, "granted"},
		{"granted in production only", api.Connection{Grants: []api.ConnectionGrant{grant(prod, apitypes.ConnectionActive, true)}}, prev, "not granted"},
		{"paused", api.Connection{Grants: []api.ConnectionGrant{grant(prod, apitypes.ConnectionPaused, true)}}, prod, "paused"},
		{"revoked", api.Connection{Waiting: true, Grants: []api.ConnectionGrant{grant(prod, apitypes.ConnectionRevoked, false)}}, prod, "revoked"},
		{"older version, a deploy waits", api.Connection{Waiting: true, Grants: []api.ConnectionGrant{grant(prod, apitypes.ConnectionActive, false)}}, prod, "waits for you"},
		{"older version of previews", api.Connection{Grants: []api.ConnectionGrant{grant(prev, apitypes.ConnectionActive, false)}}, prev, "granted, older version"},
	}
	for _, c := range cases {
		if got := grantState(c.c, c.env); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestConnectionRows(t *testing.T) {
	all := []api.Connection{
		{Name: "erp", Summary: connect.Summary{Host: "api.example-erp.com"}, Waiting: true, Unset: []string{"ERP_KEY"},
			Grants: []api.ConnectionGrant{{Environment: "previews", State: "active", Current: true, CallsToday: 4}}},
		{Name: "crm", Summary: connect.Summary{Host: "api.example-crm.com"},
			Grants: []api.ConnectionGrant{{Environment: "production", State: "paused", Current: true, CallsToday: 7}, {Environment: "previews", State: "active", Current: true, CallsToday: 2}}},
		{Name: "open"},
	}
	want := [][]string{
		{"erp", "api.example-erp.com", "waits for you", "granted", "a grant; keys ERP_KEY", "4"},
		{"crm", "api.example-crm.com", "paused", "granted", "-", "9"},
		{"open", "-", "not granted", "not granted", "-", "0"},
	}
	if got := connectionRows(all); !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
}

func TestAddressLine(t *testing.T) {
	cases := []struct {
		sum  connect.Summary
		want string
	}{
		{connect.Summary{Host: "api.example-erp.com", Port: "443", BasePath: "/v2"}, "erp sends requests to api.example-erp.com:443, below /v2."},
		{connect.Summary{Host: "api.example-erp.com", Port: "8443", BasePath: "/"}, "erp sends requests to api.example-erp.com:8443."},
		{connect.Summary{}, "erp sends requests to -:-."},
	}
	for _, c := range cases {
		if got := addressLine("erp", c.sum); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.sum, got, c.want)
		}
	}
}

func TestOperationRows(t *testing.T) {
	ops := []connect.SummaryOperation{
		{Method: "GET", Path: "/stock/**", Verb: "Read", Label: "Read stock levels"},
		{Method: "POST", Path: "/orders", Verb: "Create"},
		{Method: "TRACE", Path: "/x", Label: "odd"},
	}
	want := [][]string{
		{"  Read", "GET", "/stock/**", "Read stock levels"},
		{"  Create", "POST", "/orders", "-"},
		{"  TRACE", "TRACE", "/x", "odd"},
	}
	if got := operationRows(ops); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSecretUseAndWarnings(t *testing.T) {
	uses := []connect.Use{
		{Name: "ERP_ID", Sent: true, To: []string{"api.example-erp.com"}},
		{Name: "ERP_KEY", Sent: false, To: []string{}},
		{Name: "CLIENT_SECRET", Sent: true, To: []string{"api.example-erp.com", "login.example.com"}},
		{Name: "ODD", Sent: true},
	}
	wantRows := [][]string{
		{"  ERP_ID", "sent to api.example-erp.com"},
		{"  ERP_KEY", "only signs; it never leaves Whisk"},
		{"  CLIENT_SECRET", "sent to api.example-erp.com, login.example.com"},
		{"  ODD", "sent to the outside system"},
	}
	if got := secretRows(uses); !reflect.DeepEqual(got, wantRows) {
		t.Errorf("rows: got %q, want %q", got, wantRows)
	}
	wantWarn := []string{
		"ERP_ID is sent to api.example-erp.com with every request. That system could record it.",
		"CLIENT_SECRET is sent to api.example-erp.com, login.example.com with every request. That system could record it.",
		"ODD is sent to the outside system with every request. That system could record it.",
	}
	if got := secretWarnings(uses); !reflect.DeepEqual(got, wantWarn) {
		t.Errorf("warnings: got %q, want %q", got, wantWarn)
	}
	if got := secretWarnings(uses[1:2]); got != nil {
		t.Errorf("a key that only signs warns: %q", got)
	}
}

func TestPausePlan(t *testing.T) {
	cases := []struct {
		args     []string
		all      bool
		env      string
		wantName string
		wantEnv  apitypes.ConnectionEnvironment
		wantErr  bool
	}{
		{[]string{"erp"}, false, "", "erp", "", false},
		{[]string{"erp"}, false, "production", "erp", "production", false},
		{[]string{"erp"}, false, "previews", "erp", "previews", false},
		{[]string{"erp"}, false, "preview", "", "", true},
		{[]string{"erp"}, false, "staging", "", "", true},
		{nil, false, "", "", "", true},
		{nil, true, "", "", "", false},
		{[]string{"erp"}, true, "", "", "", true},
		{nil, true, "production", "", "", true},
	}
	for _, c := range cases {
		name, env, err := pausePlan(c.args, c.all, c.env)
		if (err != nil) != c.wantErr || name != c.wantName || env != c.wantEnv {
			t.Errorf("%v all=%v env=%q: got %q %q %v", c.args, c.all, c.env, name, env, err)
		}
		if err != nil && output.ExitCode(err) != output.ExitError {
			t.Errorf("%v: exit %d", c.args, output.ExitCode(err))
		}
	}
}

func TestPauseSentence(t *testing.T) {
	cases := []struct {
		name    string
		env     apitypes.ConnectionEnvironment
		changed int
		want    string
	}{
		{"erp", "", 2, "Paused erp in every environment (2 grants). Calls stop at once; a call already on its way finishes."},
		{"erp", "production", 1, "Paused erp in production (1 grant). Calls stop at once; a call already on its way finishes."},
		{"erp", "previews", 0, "erp had no active grant in previews, so nothing changed."},
		{"", "", 5, "Paused every connection in the business (5 grants). Calls stop at once; a call already on its way finishes."},
		{"", "", 0, "No connection in the business was active, so nothing changed."},
	}
	for _, c := range cases {
		if got := pauseSentence(c.name, c.env, c.changed); got != c.want {
			t.Errorf("%q %q %d: got %q", c.name, c.env, c.changed, got)
		}
	}
}

func TestGrantChange(t *testing.T) {
	ops := []connect.Operation{{Name: "Read stock levels", Method: "GET", Path: "/stock/**"}, {Method: "POST", Path: "/orders"}}
	cases := []struct {
		g    api.GrantNeeded
		want string
	}{
		{api.GrantNeeded{Name: "erp", Environment: "production", RecipeChanged: true}, "erp (production) with a new address or recipe"},
		{api.GrantNeeded{Name: "erp", Environment: "production", NewOperations: ops}, "erp (production) with new operations GET /stock/** (Read stock levels), POST /orders"},
		{api.GrantNeeded{Name: "erp", RecipeChanged: true, NewOperations: ops[:1]}, "erp with a new address or recipe and new operations GET /stock/** (Read stock levels)"},
		{api.GrantNeeded{Name: "erp", Environment: "production"}, "erp (production)"},
		{api.GrantNeeded{Kind: apitypes.GrantData, Name: "rows:notes", Environment: "production", Change: "1 row of notes is removed."}, "1 row of notes is removed"},
		{api.GrantNeeded{Kind: apitypes.GrantData, Name: "table:old", Environment: "production", Change: "The empty table old is removed."}, "the empty table old is removed"},
	}
	for _, c := range cases {
		if got := grantChange(c.g); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestBlockedDetail(t *testing.T) {
	grants := []any{map[string]any{"kind": "connection", "name": "erp", "environment": "production", "recipe_changed": true,
		"new_operations": []any{map[string]any{"name": "Read stock levels", "method": "GET", "path": "/stock/**"}}}}
	cases := []struct {
		name       string
		d          *werrors.Detail
		wantGrants []api.GrantNeeded
		wantUnset  []string
	}{
		{"no error", nil, nil, nil},
		{"waiting on secrets", &werrors.Detail{Code: "SECRET_UNSET", Details: map[string]any{"names": []any{"A"}}}, nil, nil},
		{"waiting on a grant", &werrors.Detail{Code: "GRANT_NEEDED", Details: map[string]any{"grants": grants, "unset_secrets": []any{"ERP_KEY"}}},
			[]api.GrantNeeded{{Kind: "connection", Name: "erp", Environment: "production", RecipeChanged: true, NewOperations: []connect.Operation{{Name: "Read stock levels", Method: "GET", Path: "/stock/**"}}}},
			[]string{"ERP_KEY"}},
		{"a grant error with nothing in it", &werrors.Detail{Code: "GRANT_NEEDED"}, nil, nil},
		{"malformed details", &werrors.Detail{Code: "GRANT_NEEDED", Details: map[string]any{"grants": "erp", "unset_secrets": 3}}, nil, nil},
	}
	for _, c := range cases {
		g, u := blockedDetail(c.d)
		if !reflect.DeepEqual(g, c.wantGrants) || !reflect.DeepEqual(u, c.wantUnset) {
			t.Errorf("%s: got %+v %v", c.name, g, u)
		}
	}
}

func TestGrantsNeededBlock(t *testing.T) {
	page := "https://whisk.run/o/acme/apps/crm/deploys?approve=d-1"
	in := []api.GrantNeeded{
		{Kind: "connection", Name: "erp", Environment: "production", RecipeChanged: true},
		{Kind: "connection", Name: "crm", Environment: "production", NewOperations: []connect.Operation{{Name: "Read contacts", Method: "GET", Path: "/contacts"}}},
	}
	cases := []struct {
		name      string
		unset     []string
		wantInFix []string
		notInFix  []string
	}{
		{"grants only", nil, []string{"allow it at " + page, "Do not try to allow it yourself"}, []string{"paste"}},
		{"grants and unset secrets", []string{"ERP_KEY"}, []string{"allow it at " + page, "They paste ERP_KEY on the same page."}, nil},
	}
	for _, c := range cases {
		e := grantsNeededBlock("d-1", in, c.unset, page)
		if e.Code != "GRANT_NEEDED" || output.ExitCode(e) != output.ExitNeedsHuman {
			t.Errorf("%s: code %s exit %d", c.name, e.Code, output.ExitCode(e))
		}
		wantMsg := "Deploy d-1 waits for an owner or admin to allow: erp (production) with a new address or recipe; crm (production) with new operations GET /contacts (Read contacts)."
		if e.Message != wantMsg {
			t.Errorf("%s: message %q", c.name, e.Message)
		}
		for _, s := range c.wantInFix {
			if !strings.Contains(e.Fix, s) {
				t.Errorf("%s: fix %q lacks %q", c.name, e.Fix, s)
			}
		}
		for _, s := range c.notInFix {
			if strings.Contains(e.Fix, s) {
				t.Errorf("%s: fix %q has %q", c.name, e.Fix, s)
			}
		}
		if strings.Contains(e.Message+e.Fix, "—") {
			t.Errorf("%s: an em dash in user-facing copy", c.name)
		}
		d := e.Details
		listed := d["grants"].([]api.GrantNeeded)
		if d["url"] != page || d["deploy_id"] != "d-1" || len(listed) != 2 || listed[0].NewOperations == nil || d["unset_secrets"] == nil {
			t.Errorf("%s: details %+v", c.name, d)
		}
		if in[0].NewOperations != nil {
			t.Errorf("%s: the block changed its input", c.name)
		}
	}
}

func TestGrantBlock(t *testing.T) {
	page := connectionURL("https://whisk.run", "acme", "crm", "erp")
	if page != "https://whisk.run/o/acme/apps/crm/secrets#system-erp" {
		t.Errorf("page: %s", page)
	}
	e := grantBlock("erp", "acme", "crm", page, nil)
	if e.Code != "NEEDS_HUMAN" || output.ExitCode(e) != output.ExitNeedsHuman || e.Details["url"] != page || e.Details["name"] != "erp" {
		t.Errorf("block: %+v", e)
	}
	if !strings.Contains(e.Fix, "whisk connections show erp") || strings.Contains(e.Fix, "secrets share") {
		t.Errorf("fix: %q", e.Fix)
	}
	e = grantBlock("erp", "acme", "crm", page, map[string][]string{"ERP_KEY": {"hub"}, "ERP_ID": {"hub", "shop"}})
	if !strings.Contains(e.Fix, "whisk secrets share ERP_ID --from hub and whisk secrets share ERP_KEY --from hub") || !strings.Contains(e.Fix, "never ask for them again") {
		t.Errorf("fix with keys elsewhere: %q", e.Fix)
	}
}

func TestWaitsForNamesWhoHoldsAKey(t *testing.T) {
	c := api.Connection{Unset: []string{"ERP_KEY", "ERP_ID"}, Elsewhere: map[string][]string{"ERP_KEY": {"hub"}}}
	if got := waitsFor(c); got != "keys ERP_KEY (held by hub: whisk secrets share ERP_KEY --from hub), ERP_ID" {
		t.Errorf("waits for: %q", got)
	}
}

func TestGrantCodesExit(t *testing.T) {
	for _, code := range []string{"GRANT_NEEDED", "CONFIRMATION_NEEDED"} {
		if got := output.ExitCode(&output.Error{Code: code}); got != output.ExitNeedsHuman {
			t.Errorf("%s: exit %d, want %d", code, got, output.ExitNeedsHuman)
		}
	}
}

func TestDeployBlockVerdict(t *testing.T) {
	const dash = "https://dash.example"
	erpNew := api.GrantNeeded{Kind: "connection", Name: "erp", Environment: "production", NewOperations: []connect.Operation{{Name: "Create sales orders", Method: "POST", Path: "/orders"}}}
	erpRecipe := api.GrantNeeded{Kind: "connection", Name: "erp", Environment: "production", RecipeChanged: true}
	grantErr := &werrors.Detail{Code: "GRANT_NEEDED", Details: map[string]any{"grants": []any{map[string]any{"kind": "connection", "name": "erp", "environment": "production",
		"new_operations": []any{map[string]any{"name": "Create sales orders", "method": "POST", "path": "/orders"}}}}, "unset_secrets": []any{"ERP_KEY"}}}
	rehearsal := &apitypes.Rehearsal{Copy: "crm_rehearsal"}
	dataGrant := api.GrantNeeded{Kind: apitypes.GrantData, Name: "contacts", Change: "Drops a column."}
	page := func(id string) string { return allowPage(dash, "acme", "crm", id) }
	cases := []struct {
		name      string
		ev        api.DeployEvent
		fetched   []api.GrantNeeded
		appUnset  []string
		rehearsal *apitypes.Rehearsal
		code      string
		message   string
		fix       string
		url       string
		hasReh    bool
	}{
		{"grants in the error", api.DeployEvent{DeployID: "d-err", Error: grantErr}, nil, nil, nil, "GRANT_NEEDED",
			"erp (production) with new operations POST /orders (Create sales orders)", "They paste ERP_KEY on the same page.", page("d-err"), false},
		{"grants only on the deploy record", api.DeployEvent{DeployID: "d-rec"}, []api.GrantNeeded{erpRecipe}, nil, nil, "GRANT_NEEDED",
			"erp (production) with a new address or recipe", "", page("d-rec"), false},
		{"the error's grants beat the fetched ones", api.DeployEvent{DeployID: "d-err", Error: grantErr}, []api.GrantNeeded{erpRecipe}, nil, nil, "GRANT_NEEDED",
			"new operations POST /orders", "", page("d-err"), false},
		{"event unset overrides the error's", api.DeployEvent{DeployID: "d-err", Error: grantErr, Unset: []string{"OTHER_KEY"}}, nil, nil, nil, "GRANT_NEEDED",
			"", "They paste OTHER_KEY on the same page.", page("d-err"), false},
		{"a data grant carries the rehearsal", api.DeployEvent{DeployID: "d-data"}, []api.GrantNeeded{dataGrant}, nil, rehearsal, "GRANT_NEEDED",
			"", "whisk db query --database crm_rehearsal.", page("d-data"), true},
		{"a rehearsal is left out without a data grant", api.DeployEvent{DeployID: "d-rec"}, []api.GrantNeeded{erpNew}, nil, rehearsal, "GRANT_NEEDED",
			"", "", page("d-rec"), false},
		{"secrets from the event", api.DeployEvent{DeployID: "d-sec", Unset: []string{"XERO_KEY", "ERP_ID"}}, nil, []string{"IGNORED"}, nil, "NEEDS_HUMAN",
			"Deploy d-sec is blocked until 2 secret(s) have a value: XERO_KEY, ERP_ID.", "", "", false},
		{"nothing named falls back to the app's unset secrets", api.DeployEvent{DeployID: "d-sec"}, nil, []string{"XERO_KEY"}, nil, "NEEDS_HUMAN",
			"Deploy d-sec is blocked until 1 secret(s) have a value: XERO_KEY.", "", "", false},
		{"secret page named by the error", api.DeployEvent{DeployID: "d-sec", Error: &werrors.Detail{Code: "SECRET_UNSET", Details: map[string]any{"url": dash + "/o/acme/apps/crm/deploys?approve=d-sec"}}}, nil, []string{"XERO_KEY"}, nil, "NEEDS_HUMAN",
			"XERO_KEY", "Ask an owner or admin to open " + dash + "/o/acme/apps/crm/deploys?approve=d-sec and paste the values there.", dash + "/o/acme/apps/crm/deploys?approve=d-sec", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := deployBlockVerdict(c.ev, c.fetched, c.appUnset, c.rehearsal, dash, "acme", "crm", time.UTC)
			if e == nil || e.Code != c.code || !strings.Contains(e.Message, c.message) || !strings.Contains(e.Fix, c.fix) || e.Details["deploy_id"] != c.ev.DeployID {
				t.Fatalf("verdict %+v", e)
			}
			if c.url != "" && e.Details["url"] != c.url {
				t.Errorf("url %v, want %s", e.Details["url"], c.url)
			}
			if _, has := e.Details["rehearsal"]; has != c.hasReh {
				t.Errorf("rehearsal in details: %v", has)
			}
		})
	}
	for _, c := range []struct {
		name string
		ev   api.DeployEvent
		sec  []string
	}{
		{"error unset only", api.DeployEvent{DeployID: "x", Error: &werrors.Detail{Code: "GRANT_NEEDED", Details: map[string]any{"unset_secrets": []any{"A"}}}}, []string{"A"}},
		{"event unset", api.DeployEvent{DeployID: "x", Unset: []string{"B"}}, []string{"B"}},
		{"nothing", api.DeployEvent{DeployID: "x"}, nil},
	} {
		if _, unset := blockedSets(c.ev); !reflect.DeepEqual(unset, c.sec) {
			t.Errorf("%s: blockedSets unset %v, want %v", c.name, unset, c.sec)
		}
	}
	grants := []api.GrantNeeded{erpNew}
	if needsGrantFetch(grants) || !needsGrantFetch(nil) || needsAppUnset(grants, nil) || needsAppUnset(nil, []string{"A"}) || !needsAppUnset(nil, nil) || hasDataGrant(grants) || !hasDataGrant([]api.GrantNeeded{dataGrant}) {
		t.Error("the fetch predicates")
	}
}

func TestPromotionBlock(t *testing.T) {
	if promotionBlock("d1", nil) != nil || promotionBlock("d1", &werrors.Detail{Code: "GRANT_NEEDED"}) != nil {
		t.Error("only a promotion refusal blocks")
	}
	e := promotionBlock("d1", &werrors.Detail{Code: "PROMOTED_APP_REQUIRED", Message: "Promote it.", Fix: "Run whisk promote.", Details: map[string]any{"app": "crm"}})
	if e == nil || e.Code != "NEEDS_HUMAN" || e.Message != "Deploy d1 is blocked: Promote it." || e.Fix != "Run whisk promote." || e.Details["app"] != "crm" || e.Details["blocked_on"] != "PROMOTED_APP_REQUIRED" || e.Details["deploy_id"] != "d1" {
		t.Errorf("promotion block %+v", e)
	}
}

func TestAIRows(t *testing.T) {
	until := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	a := &apitypes.ConnectionAI{
		Windows: []apitypes.AIWindow{
			{Period: apitypes.AIPeriod("day"), Cap: 5, Spent: 1.234, Until: &until},
			{Period: apitypes.AIPeriod("month"), Cap: 50, Spent: 50.02, Stopped: true, Until: &until},
			{Period: apitypes.AIPeriod("total"), Cap: 100, Spent: 100, Stopped: true},
		},
		Unreadable: []apitypes.AIUnreadable{{DeployID: "dep_1", Operation: "Write replies", At: until}},
	}
	rows := aiWindowRows(a, time.Local)
	if len(rows) != 3 || rows[0][2] != "1.23" || rows[0][3] != "running" || !strings.HasPrefix(rows[1][3], "stopped until 2026-") || rows[2][3] != "stopped until the cap is raised" {
		t.Fatalf("windows %v", rows)
	}
	parts := aiPartRows([]connect.AIPart{{At: []string{"/usage/input_tokens", "/message/usage/input_tokens"}, USDPerMillion: 3}, {At: []string{"/usage/cost"}, USDEach: 1}})
	if parts[0][0] != "  /usage/input_tokens or /message/usage/input_tokens" || parts[0][1] != "US$3 per million" || parts[1][1] != "US$1 each" {
		t.Fatalf("parts %v", parts)
	}
	lines := aiUnreadableLines(a, time.Local)
	if len(lines) != 1 || !strings.Contains(lines[0], `deploy dep_1: an answer to "Write replies"`) {
		t.Fatalf("unreadable %v", lines)
	}
	if aiWindowRows(nil, time.Local) == nil || aiUnreadableLines(nil, time.Local) != nil {
		t.Fatal("no AI part has no rows")
	}
}

func TestLimitPlan(t *testing.T) {
	cases := []struct {
		name              string
		lim               connect.SpendCap
		perMinute, perDay int
		env               string
		want              apitypes.ConnectionEnvironment
		code              string
	}{
		{"a month in production", connect.SpendCap{PerMonth: 20}, 0, 0, "production", apitypes.ConnectionProduction, ""},
		{"previews", connect.SpendCap{PerDay: 1}, 0, 0, "previews", apitypes.ConnectionPreviews, ""},
		{"calls a minute", connect.SpendCap{}, 900, 0, "production", apitypes.ConnectionProduction, ""},
		{"calls a day", connect.SpendCap{}, 0, 250000, "previews", apitypes.ConnectionPreviews, ""},
		{"calls and spending together", connect.SpendCap{PerMonth: 20}, 900, 250000, "production", apitypes.ConnectionProduction, ""},
		{"nothing named", connect.SpendCap{}, 0, 0, "production", "", "INVALID_REQUEST"},
		{"negative calls", connect.SpendCap{}, -5, 0, "production", "", "INVALID_REQUEST"},
		{"too small", connect.SpendCap{PerMonth: 0.001}, 0, 0, "production", "", "INVALID_REQUEST"},
		{"too small beside calls", connect.SpendCap{PerMonth: 0.001}, 900, 0, "production", "", "INVALID_REQUEST"},
		{"not an environment", connect.SpendCap{}, 900, 0, "staging", "", "INVALID_REQUEST"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := limitPlan(c.lim, c.lim != (connect.SpendCap{}), c.perMinute, c.perDay, c.env)
			code := ""
			if e, ok := errors.AsType[*output.Error](err); ok {
				code = e.Code
			}
			if got != c.want || code != c.code || (err == nil) != (c.code == "") {
				t.Fatalf("limitPlan = %q, %v; want %q, %s", got, err, c.want, c.code)
			}
		})
	}
	g := api.ConnectionGrant{LimitPerMinute: 900, LimitPerDay: 250000}
	if got := callsSentence("erp", apitypes.ConnectionProduction, g); got != "erp may now make up to 900 calls a minute and 250,000 a day in production." {
		t.Errorf("callsSentence = %q", got)
	}
	if got := limitSentence("openrouter", apitypes.ConnectionProduction, connect.SpendCap{PerDay: 2, PerMonth: 20}); got != "openrouter may now spend US$2.00 a day, US$20.00 a month in production." {
		t.Errorf("limitSentence = %q", got)
	}
}
