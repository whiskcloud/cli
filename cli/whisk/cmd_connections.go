package whisk

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/connect"
	werrors "github.com/whisk-run/contract/errors"
)

func connectionsCommand() *cobra.Command {
	return &cobra.Command{Use: "connections", Aliases: []string{"connection"}, Short: "Outside systems the app reaches through Whisk's broker",
		Long: "Outside systems the app reaches through Whisk's broker without holding their credential. " +
			"For the app's own database, whisk db connect opens a tunnel for psql or a GUI and prints its connection string."}
}

func connectionsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Each connection: grants by environment, state, what waits, calls today",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func connectionsShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show NAME",
		Short: "Whisk's summary of what a grant allows, and how each secret is used",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func connectionsGrantCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "grant NAME",
		Short: "The link where a person grants it; exits 2, always",
		Long: `Only a person grants a connection, freshly signed in, on the app's
connections page. The CLI never grants, so this prints the NEEDS_HUMAN block with that page
and exits 2. Relay it to the human and say plainly what each operation lets the app do.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func connectionsPauseCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "pause NAME [--env production|previews] | pause --all",
		Short: "Stop a connection's calls now, or every connection's in the business with --all",
		Long: `Pausing only takes access away, so an agent may: it is the first thing to do when an app may be
misbehaving. Calls stop at once; a call already on its way finishes. Without --env the
connection is paused in every environment. --all pauses every connection of every app in the
business. Resuming is a person's, in the dashboard.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func connectionsLimitCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "limit NAME [--calls-per-minute N] [--calls-per-day N] [--per-month USD] [--per-day USD] [--per-week USD] [--total USD] [--env production|previews]",
		Short: "Set how many calls a connection may make, or how much an AI connection may spend",
		Long: `Sets a connection's limits, in force from the next call with no push: calls refused at
the old limit go on at once if the new one is higher.

--calls-per-minute and --calls-per-day are how many calls the app may make through the
connection (600 a minute and 100,000 a day unless someone changed them; at most 1,000 a minute
and 1,000,000 a day). Raise them to fit the app's work, and keep them below what the outside
system itself allows. A limit you leave out keeps its value.

--per-day, --per-week, --per-month and --total set an AI connection's spending limit in US
dollars. Ask your person how much the app may spend first and set what they choose; they can
change it themselves on the app's page.

Without --env it is production's.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func connectionsURL(dash, org, app string) string {
	return appPage(dash, org, app, "/secrets")
}

func connectionURL(dash, org, app, name string) string {
	return connectionsURL(dash, org, app) + "#system-" + name
}

func findConnection(all []api.Connection, name string) (api.Connection, bool) {
	for _, c := range all {
		if c.Name == name {
			return c, true
		}
	}
	return api.Connection{}, false
}

func connectionListBlocks(all []api.Connection, url string) []reportBlock {
	if len(all) == 0 {
		return []reportBlock{{Text: "This app declares no connections. Declare one under connections: in whisk.yaml."}}
	}
	return []reportBlock{
		{Header: []string{"NAME", "HOST", "PRODUCTION", "PREVIEWS", "WAITS FOR", "CALLS TODAY"}, Rows: connectionRows(all)},
		{Text: "A person grants, resumes and revokes them at " + url},
	}
}

func connectionNotFound(org, app, name string) *output.Error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s declares no connection named %s.", app, name),
		"Run whisk connections list to see the app's connections.", map[string]any{"connection": name, "org": org, "app": app})
}

type connectionPage struct {
	Secrets string
	Grants  string
}

func connectionBlocks(p output.Printer, c api.Connection, page connectionPage, loc *time.Location) []reportBlock {
	return slices.Concat(
		[]reportBlock{{Text: addressLine(c.Name, c.Summary)}},
		connectionNotes(p, c.Summary),
		[]reportBlock{{}, {Text: "What the app may do:"}, {Header: []string{"  ACTION", "METHOD", "PATH", "THE APP CALLS THIS"}, Rows: operationRows(c.Summary.Operations)}, {}},
		keyBlocks(p, c.Summary.Secrets),
		[]reportBlock{{Text: "The app may send anything these addresses accept."}, {}},
		aiBlocks(p, c, loc),
		[]reportBlock{grantReport(loc, c, apitypes.ConnectionProduction), grantReport(loc, c, apitypes.ConnectionPreviews)},
		unsetBlocks(c.Unset, page.Secrets),
		[]reportBlock{{Text: "A person grants, resumes or revokes it at " + page.Grants}},
	)
}

func grantReport(loc *time.Location, c api.Connection, env apitypes.ConnectionEnvironment) reportBlock {
	return reportBlock{Text: fmt.Sprintf("%s: %s", env, grantLine(loc, c, env))}
}

func connectionNotes(p output.Printer, sum connect.Summary) []reportBlock {
	return slices.Concat(
		lo.Ternary(sum.Insecure, []reportBlock{{Text: p.Warn("Warning:") + " the address is not https, so calls and keys cross the network readable."}}, nil),
		lo.Ternary(sum.TokenHost != "", []reportBlock{{Text: "It first fetches a token from " + sum.TokenHost + "."}}, nil),
		lo.Ternary(sum.SignsBody, []reportBlock{{Text: "Its recipe signs each request's body."}}, nil),
	)
}

func keyBlocks(p output.Printer, uses []connect.Use) []reportBlock {
	return slices.Concat(keyTable(uses), lo.Map(secretWarnings(uses), func(warn string, _ int) reportBlock {
		return reportBlock{Text: p.Warn("Warning:") + " " + warn}
	}))
}

func keyTable(uses []connect.Use) []reportBlock {
	if len(uses) == 0 {
		return []reportBlock{{Text: "Keys: none. The recipe sends no credential."}}
	}
	return []reportBlock{{Text: "How each key is used:"}, {Header: []string{"  KEY", "USE"}, Rows: secretRows(uses)}}
}

func aiBlocks(p output.Printer, c api.Connection, loc *time.Location) []reportBlock {
	if c.Summary.AI == nil {
		return nil
	}
	return slices.Concat(
		[]reportBlock{
			{Text: "AI spend cap, in US dollars:"},
			{Header: []string{"  WINDOW", "CAP", "SPENT", "CALLS"}, Rows: aiWindowRows(c.AI, loc)},
			{Text: "What each answer costs:"},
			{Header: []string{"  NUMBER AT", "PRICE"}, Rows: aiPartRows(c.Summary.AI.Parts)},
		},
		lo.Map(aiUnreadableLines(c.AI, loc), func(line string, _ int) reportBlock {
			return reportBlock{Text: p.Warn("Stopped:") + " " + line}
		}),
		[]reportBlock{{}},
	)
}

func unsetBlocks(unset []string, secretsPage string) []reportBlock {
	if len(unset) == 0 {
		return nil
	}
	return []reportBlock{{Text: fmt.Sprintf("Keys with no value yet: %s. Set them at %s", strings.Join(unset, ", "), pasteURL(secretsPage, unset))}}
}

func grantIn(c api.Connection, env apitypes.ConnectionEnvironment) (api.ConnectionGrant, bool) {
	for _, g := range c.Grants {
		if g.Environment == env {
			return g, true
		}
	}
	return api.ConnectionGrant{}, false
}

func grantState(c api.Connection, env apitypes.ConnectionEnvironment) string {
	g, ok := grantIn(c, env)
	switch {
	case !ok && c.Waiting && env == apitypes.ConnectionProduction:
		return "waits for you"
	case !ok:
		return "not granted"
	case g.State == apitypes.ConnectionRevoked:
		return "revoked"
	case g.State == apitypes.ConnectionPaused:
		return "paused"
	case !g.Current && c.Waiting && env == apitypes.ConnectionProduction:
		return "waits for you"
	case !g.Current:
		return "granted, older version"
	}
	return "granted"
}

func grantLine(loc *time.Location, c api.Connection, env apitypes.ConnectionEnvironment) string {
	state := grantState(c, env)
	g, ok := grantIn(c, env)
	if !ok {
		return state
	}
	line := fmt.Sprintf("%s; granted by %s on %s; up to %d calls a minute and %d a day; %d calls and %d refused today",
		state, orDash(g.GrantedBy), atIn(loc, g.GrantedAt), g.LimitPerMinute, g.LimitPerDay, g.CallsToday, g.RefusedToday)
	if len(g.Missing) > 0 {
		return line + "; not yet granted: " + operationList(g.Missing)
	}
	return line
}

func waitsFor(c api.Connection) string {
	held := lo.Map(c.Unset, func(n string, _ int) string {
		if apps := c.Elsewhere[n]; len(apps) > 0 {
			return fmt.Sprintf("%s (held by %s: whisk secrets share %s --from %s)", n, strings.Join(apps, ", "), n, apps[0])
		}
		return n
	})
	parts := slices.Concat(
		lo.Ternary(c.Waiting, []string{"a grant"}, nil),
		lo.Ternary(len(held) > 0, []string{"keys " + strings.Join(held, ", ")}, nil),
	)
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "; ")
}

func callsToday(c api.Connection) int {
	return lo.SumBy(c.Grants, func(g api.ConnectionGrant) int { return g.CallsToday })
}

func connectionRows(all []api.Connection) [][]string {
	return lo.Map(all, func(c api.Connection, _ int) []string {
		return []string{c.Name, orDash(c.Summary.Host), grantState(c, apitypes.ConnectionProduction), grantState(c, apitypes.ConnectionPreviews), waitsFor(c), fmt.Sprint(callsToday(c))}
	})
}

func addressLine(name string, sum connect.Summary) string {
	line := fmt.Sprintf("%s sends requests to %s:%s", name, orDash(sum.Host), orDash(sum.Port))
	if sum.BasePath != "" && sum.BasePath != "/" {
		return line + ", below " + sum.BasePath + "."
	}
	return line + "."
}

func operationRows(ops []connect.SummaryOperation) [][]string {
	return lo.Map(ops, func(o connect.SummaryOperation, _ int) []string {
		return []string{"  " + lo.CoalesceOrEmpty(o.Verb, o.Method), o.Method, o.Path, orDash(o.Label)}
	})
}

func secretUse(u connect.Use) string {
	if !u.Sent {
		return "only signs; it never leaves Whisk"
	}
	return "sent to " + hostList(u.To)
}

func hostList(hosts []string) string {
	if len(hosts) == 0 {
		return "the outside system"
	}
	return strings.Join(hosts, ", ")
}

func secretRows(uses []connect.Use) [][]string {
	return lo.Map(uses, func(u connect.Use, _ int) []string {
		return []string{"  " + u.Name, secretUse(u)}
	})
}

func secretWarnings(uses []connect.Use) []string {
	return slices.Concat(lo.FilterMap(uses, func(u connect.Use, _ int) (string, bool) {
		return fmt.Sprintf("%s is sent to %s with every request. That system could record it.", u.Name, hostList(u.To)), u.Sent
	}))
}

func grantBlock(name, org, app, page string, elsewhere map[string][]string) *output.Error {
	fix := fmt.Sprintf("Ask an owner or admin to open %s and tap Grant (and previews, if a preview needs it). Tell them plainly what each operation lets the app do (whisk connections show %s). A deploy waiting on it starts when it is granted.", page, name)
	refused := func(fix string, details map[string]any) *output.Error {
		return &output.Error{
			Code:    "NEEDS_HUMAN",
			Message: fmt.Sprintf("Granting %s is for a person, freshly signed in, in the dashboard; the CLI never grants.", name),
			Fix:     fix,
			Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
			Details: details,
		}
	}
	share := shareCommands(elsewhere)
	if len(share) == 0 {
		return refused(fix, map[string]any{"url": page, "name": name, "org": org, "app": app})
	}
	return refused("The business already holds its keys: run "+strings.Join(share, " and ")+" (no value is shown or sent), never ask for them again. Then: "+fix,
		map[string]any{"url": page, "name": name, "org": org, "app": app, "elsewhere": elsewhere, "share": share})
}

func shareCommands(elsewhere map[string][]string) []string {
	return lo.FilterMap(slices.Sorted(maps.Keys(elsewhere)), func(n string, _ int) (string, bool) {
		apps := elsewhere[n]
		if len(apps) == 0 {
			return "", false
		}
		return fmt.Sprintf("whisk secrets share %s --from %s", n, apps[0]), true
	})
}

func setsCallLimits(calls apitypes.ConnectionLimitsRequest) bool {
	return calls.LimitPerMinute != 0 || calls.LimitPerDay != 0
}

type limitChange struct {
	Fields    map[string]any
	Sentences []string
}

func callLimitChange(name string, env apitypes.ConnectionEnvironment, c api.Connection) limitChange {
	g, _ := grantIn(c, env)
	return limitChange{
		Fields:    map[string]any{"limit_per_minute": g.LimitPerMinute, "limit_per_day": g.LimitPerDay},
		Sentences: []string{callsSentence(name, env, g)},
	}
}

func spendCapChange(name string, env apitypes.ConnectionEnvironment, lim connect.SpendCap, c api.Connection) limitChange {
	return limitChange{Fields: map[string]any{"spend_cap": lim, "ai": c.AI}, Sentences: []string{limitSentence(name, env, lim)}}
}

func pausePlan(args []string, all bool, env string) (string, apitypes.ConnectionEnvironment, error) {
	if all {
		if len(args) > 0 || env != "" {
			return "", "", output.New("INVALID_REQUEST", "--all pauses every connection in the business, so it takes no NAME and no --env.",
				"Run whisk connections pause --all, or whisk connections pause NAME [--env production|previews].", nil)
		}
		return "", "", nil
	}
	if len(args) == 0 {
		return "", "", output.New("INVALID_REQUEST", "Name the connection to pause, or pass --all.",
			"Run whisk connections pause NAME, or whisk connections pause --all to stop every connection in the business.", nil)
	}
	switch apitypes.ConnectionEnvironment(env) {
	case "", apitypes.ConnectionProduction, apitypes.ConnectionPreviews:
		return args[0], apitypes.ConnectionEnvironment(env), nil
	}
	return "", "", output.New("INVALID_REQUEST", fmt.Sprintf("--env %q is not an environment a connection is granted for.", env),
		"Pass --env production or --env previews, or leave it out to pause every environment.", map[string]any{"env": env})
}

func limitPlan(lim connect.SpendCap, spend bool, perMinute, perDay int, env string) (apitypes.ConnectionEnvironment, error) {
	calls := perMinute != 0 || perDay != 0
	switch {
	case !calls && !spend:
		return "", output.New("INVALID_REQUEST", "Name a new limit: --calls-per-minute or --calls-per-day, or for an AI connection a spending limit.",
			"Run whisk connections limit NAME --calls-per-minute <calls>, or whisk connections limit NAME --per-month <dollars> with the amount your person chose.", nil)
	case perMinute < 0 || perDay < 0:
		return "", output.New("INVALID_REQUEST", "Call limits are whole numbers from 1: up to 1,000 a minute and 1,000,000 a day.",
			"Pass --calls-per-minute and --calls-per-day within those bounds, or leave one out to keep it.", map[string]any{"calls_per_minute": perMinute, "calls_per_day": perDay})
	}
	if spend {
		if problems := connect.CapProblems(lim); len(problems) > 0 {
			return "", output.New("INVALID_REQUEST", "A spending limit names at least one of --per-day, --per-week, --per-month or --total, each "+problems[0].Message+".",
				"Ask your person how much the app may spend, then run whisk connections limit NAME --per-month <dollars>.", nil)
		}
	}
	switch e := apitypes.ConnectionEnvironment(env); e {
	case apitypes.ConnectionProduction, apitypes.ConnectionPreviews:
		return e, nil
	}
	return "", output.New("INVALID_REQUEST", fmt.Sprintf("--env %q is not an environment a connection is allowed in.", env),
		"Pass --env production or --env previews.", map[string]any{"env": env})
}

func callsSentence(name string, env apitypes.ConnectionEnvironment, g api.ConnectionGrant) string {
	return fmt.Sprintf("%s may now make up to %s calls a minute and %s a day in %s.", name, thousands(g.LimitPerMinute), thousands(g.LimitPerDay), env)
}

func limitSentence(name string, env apitypes.ConnectionEnvironment, lim connect.SpendCap) string {
	words := map[string]string{connect.PeriodDay: "a day", connect.PeriodWeek: "a week", connect.PeriodMonth: "a month", connect.PeriodTotal: "in all"}
	caps := lim.Caps()
	parts := lo.FilterMap(connect.Periods, func(p string, _ int) (string, bool) {
		v, ok := caps[p]
		return fmt.Sprintf("US$%.2f %s", v, words[p]), ok
	})
	return fmt.Sprintf("%s may now spend %s in %s.", name, strings.Join(parts, ", "), env)
}

func pauseSentence(name string, env apitypes.ConnectionEnvironment, changed int) string {
	grants := lo.Ternary(changed == 1, "grant", "grants")
	switch {
	case name == "" && changed == 0:
		return "No connection in the business was active, so nothing changed."
	case name == "":
		return fmt.Sprintf("Paused every connection in the business (%d %s). Calls stop at once; a call already on its way finishes.", changed, grants)
	}
	where := lo.CoalesceOrEmpty(string(env), "every environment")
	if changed == 0 {
		return fmt.Sprintf("%s had no active grant in %s, so nothing changed.", name, where)
	}
	return fmt.Sprintf("Paused %s in %s (%d %s). Calls stop at once; a call already on its way finishes.", name, where, changed, grants)
}

func pauseBlocks(name string, env apitypes.ConnectionEnvironment, changed int, url string) []reportBlock {
	return slices.Concat(
		[]reportBlock{{Text: pauseSentence(name, env, changed)}},
		lo.Ternary(changed > 0, []reportBlock{{Text: "An owner or admin resumes it at " + url}}, nil),
	)
}

func operationList(ops []connect.Operation) string {
	return strings.Join(lo.Map(ops, func(o connect.Operation, _ int) string {
		if o.Name != "" {
			return o.Method + " " + o.Path + " (" + o.Name + ")"
		}
		return o.Method + " " + o.Path
	}), ", ")
}

func allowPage(dash, org, app, deployID string) string {
	return appPage(dash, org, app, "/deploys?approve="+url.QueryEscape(deployID))
}

func grantChange(g api.GrantNeeded) string {
	if g.Kind == apitypes.GrantSecret || g.Kind == apitypes.GrantAccess || g.Kind == apitypes.GrantData {
		return plainChange(g)
	}
	what := slices.Concat(
		lo.Ternary(g.RecipeChanged, []string{"a new address or recipe"}, nil),
		lo.Ternary(len(g.NewOperations) > 0, []string{"new operations " + operationList(g.NewOperations)}, nil),
	)
	if len(what) == 0 {
		return grantSubject(g)
	}
	return grantSubject(g) + " with " + strings.Join(what, " and ")
}

func grantSubject(g api.GrantNeeded) string {
	if g.Environment != "" {
		return g.Name + " (" + string(g.Environment) + ")"
	}
	return g.Name
}

func plainChange(g api.GrantNeeded) string {
	c := strings.TrimSuffix(g.Change, ".")
	switch {
	case len(c) > 1 && c[0] >= 'A' && c[0] <= 'Z' && (c[1] < 'A' || c[1] > 'Z'):
		return strings.ToLower(c[:1]) + c[1:]
	case c != "":
		return c
	}
	return string(g.Kind) + " " + g.Name
}

func blockedDetail(d *werrors.Detail) ([]api.GrantNeeded, []string) {
	if d == nil || d.Code != "GRANT_NEEDED" || d.Details == nil {
		return nil, nil
	}
	var grants []api.GrantNeeded
	if raw, err := json.Marshal(d.Details["grants"]); err == nil {
		_ = json.Unmarshal(raw, &grants)
	}
	var unset []string
	if raw, err := json.Marshal(d.Details["unset_secrets"]); err == nil {
		_ = json.Unmarshal(raw, &unset)
	}
	return grants, unset
}

func grantsNeededBlock(deployID string, grants []api.GrantNeeded, unset []string, page string) *output.Error {
	listed := lo.Map(grants, func(g api.GrantNeeded, _ int) api.GrantNeeded { return listedGrant(g) })
	names := lo.Map(grants, func(g api.GrantNeeded, _ int) string { return g.Name })
	changes := lo.Map(listed, func(g api.GrantNeeded, _ int) string { return grantChange(g) })
	who := allower(grants)
	message := fmt.Sprintf("Deploy %s waits for %s to allow: %s.", deployID, who, strings.Join(changes, "; "))
	fix := fmt.Sprintf("Ask %s to allow it at %s: it takes one step there, signed in. Tell them plainly what each item lets the app do. Do not try to allow it yourself: only a person, freshly signed in, can. The deploy starts when it is allowed.", who, page)
	return &output.Error{
		Code:    "GRANT_NEEDED",
		Message: message,
		Fix:     fix + pasteNote(unset),
		Docs:    werrors.DocsBase + "GRANT_NEEDED",
		Details: map[string]any{"deploy_id": deployID, "grants": listed, "names": names, "unset_secrets": nonNilStrings(unset), "url": page},
	}
}

func listedGrant(g api.GrantNeeded) api.GrantNeeded {
	return api.GrantNeeded{
		Kind: g.Kind, Name: g.Name, Environment: g.Environment, Hash: g.Hash, RecipeChanged: g.RecipeChanged, Change: g.Change, AI: g.AI,
		NewOperations: lo.Ternary(g.NewOperations == nil, []connect.Operation{}, g.NewOperations),
		SetBy:         g.SetBy, SetByName: g.SetByName,
	}
}

func pasteNote(unset []string) string {
	if len(unset) == 0 {
		return ""
	}
	return fmt.Sprintf(" They paste %s on the same page.", strings.Join(unset, ", "))
}

func allower(grants []api.GrantNeeded) string {
	if len(grants) == 0 {
		return "an owner or admin"
	}
	name := grants[0].SetByName
	shared := lo.EveryBy(grants, func(g api.GrantNeeded) bool {
		return (g.Kind == apitypes.GrantSecret || g.Kind == apitypes.GrantConnection) && g.SetBy != "" && g.SetByName != "" && g.SetByName == name
	})
	if !shared {
		return "an owner or admin"
	}
	return name + " or an owner"
}

func keysPage(d *werrors.Detail, secretsPage string, names []string) string {
	if d != nil && d.Code == "SECRET_UNSET" && d.Details != nil {
		if u, ok := d.Details["url"].(string); ok && strings.Contains(u, "?approve=") {
			return u
		}
	}
	return pasteURL(secretsPage, names)
}

func aiWindowRows(a *apitypes.ConnectionAI, loc *time.Location) [][]string {
	if a == nil {
		return [][]string{}
	}
	return lo.Map(a.Windows, func(w apitypes.AIWindow, _ int) []string {
		return []string{"  " + string(w.Period), fmt.Sprintf("%.2f", w.Cap), fmt.Sprintf("%.2f", w.Spent), spendCalls(w, loc)}
	})
}

func spendCalls(w apitypes.AIWindow, loc *time.Location) string {
	switch {
	case w.Stopped && w.Until != nil:
		return "stopped until " + inZone(loc, w.Until)
	case w.Stopped:
		return "stopped until the cap is raised"
	}
	return "running"
}

func aiPartRows(parts []connect.AIPart) [][]string {
	return lo.Map(parts, func(p connect.AIPart, _ int) []string {
		price := fmt.Sprintf("US$%g per million", p.USDPerMillion)
		if p.USDEach > 0 {
			return []string{"  " + strings.Join(p.At, " or "), fmt.Sprintf("US$%g each", p.USDEach)}
		}
		return []string{"  " + strings.Join(p.At, " or "), price}
	})
}

func aiUnreadableLines(a *apitypes.ConnectionAI, loc *time.Location) []string {
	if a == nil {
		return nil
	}
	return lo.Map(a.Unreadable, func(u apitypes.AIUnreadable, _ int) string {
		return fmt.Sprintf("deploy %s: an answer to %q at %s named none of the cost parts. Fix ai.cost in whisk.yaml and deploy again.", u.DeployID, u.Operation, atIn(loc, u.At))
	})
}
