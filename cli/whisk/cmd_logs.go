package whisk

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func logsResult(org, app string, page apitypes.LogPage) map[string]any {
	out := map[string]any{"org": org, "app": app, "lines": orEmpty(page.Items)}
	return lo.Ternary(page.SearchedTo == nil, out, lo.Assign(out, map[string]any{"searched_to": page.SearchedTo}))
}

func logsView(loc *time.Location, page apitypes.LogPage, raw bool) string {
	lines := strings.Join(lo.Map(page.Items, func(l api.LogLine, _ int) string { return formatLine(loc, l, raw) + "\n" }), "")
	switch {
	case page.SearchedTo != nil:
		at := page.SearchedTo.Format(time.RFC3339Nano)
		return lines + fmt.Sprintf("The search ran out of time, so lines before %s are missing. For those, run it again with --until %s.\n", page.SearchedTo.In(loc).Format("2006-01-02 15:04:05"), at)
	case lines == "":
		return "Nothing in that window. The app prints to stdout and stderr; anything it prints appears here.\n"
	}
	return lines
}

func renderLogDestinations(loc *time.Location, list api.LogDestinations, page string) tabledText {
	plan := lo.Ternary(!list.Included, fmt.Sprintf("The business's plan does not include forwarding logs. An owner changes the plan at %s.\n", strings.Replace(page, "/settings#logs", "/billing", 1)), "")
	if len(list.Items) == 0 {
		return tabledText{Before: plan + lo.Ternary(list.Included, fmt.Sprintf("Logs are not forwarded anywhere. An owner adds a destination at %s.\n", page), "")}
	}
	return tabledText{
		Before: plan,
		Header: []string{"ID", "KIND", "WHERE", "STATUS", "LINES SENT", "LAST SENT", "LAST ERROR"},
		Rows: lo.Map(list.Items, func(d apitypes.LogDestination, _ int) []string {
			last := lo.Ternary(d.LastSentAt.IsZero(), "-", d.LastSentAt.In(loc).Format("2006-01-02 15:04:05"))
			return []string{d.ID, string(d.Kind), d.Where, string(d.Status), fmt.Sprint(d.LinesSent), last, orDash(d.LastError)}
		}),
	}
}

func formatLine(loc *time.Location, l api.LogLine, asJSON bool) string {
	if asJSON && l.JSON != nil {
		if raw, err := json.Marshal(l.JSON); err == nil {
			return string(raw)
		}
	}
	at := l.At.In(loc).Format("15:04:05.000")
	if l.JSON == nil {
		return at + lo.Ternary(l.Stream == "stderr", " stderr", "") + "  " + l.Line
	}
	return fmt.Sprintf("%s %-5s %s", at, strings.ToUpper(cmp.Or(logLevel(l), "-")), readableJSON(l.JSON))
}

var numberedLevels = []struct {
	at   float64
	name string
}{{60, "fatal"}, {50, "error"}, {40, "warn"}, {30, "info"}, {20, "debug"}, {10, "trace"}}

func logLevel(l api.LogLine) string {
	if l.Stream == "platform" {
		return "platform"
	}
	for _, k := range []string{"level", "severity", "lvl"} {
		switch v := l.JSON[k].(type) {
		case string:
			return strings.ToLower(v)
		case float64:
			for _, n := range numberedLevels {
				if v >= n.at {
					return n.name
				}
			}
			return "trace"
		}
	}
	if l.Stream == "stderr" {
		return "error"
	}
	return ""
}

var (
	logQuietKeys       = []string{"level", "severity", "lvl", "time", "timestamp", "ts", "@timestamp", "pid", "hostname", "v", "app", "msg", "message"}
	logRequestKeys     = []string{"method", "path", "url", "status", "statusCode", "status_code", "ms", "duration_ms", "responseTime", "response_time", "user", "req", "res"}
	logGenericMessages = []string{"request", "request completed", "request finished", "http request", "incoming request", "response", "access"}
)

func firstText(vs ...any) string {
	for _, v := range vs {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func firstNumber(vs ...any) (float64, bool) {
	for _, v := range vs {
		if n, ok := v.(float64); ok {
			return n, true
		}
	}
	return 0, false
}

func objectOf(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func requestStatus(j, res map[string]any) []string {
	code, ok := firstNumber(j["status"], j["statusCode"], j["status_code"], res["statusCode"], res["status"])
	if !ok {
		return nil
	}
	return []string{fmt.Sprint(code)}
}

func requestTook(j map[string]any) []string {
	ms, ok := firstNumber(j["ms"], j["duration_ms"], j["responseTime"], j["response_time"])
	if !ok || !(ms >= 0) {
		return nil
	}
	return []string{time.Duration(ms * float64(time.Millisecond)).Round(roundFor(ms)).String()}
}

func requestParts(j map[string]any, method, path string) []string {
	res, user := objectOf(j["res"]), objectOf(j["user"])
	who := lo.Compact([]string{firstText(j["user"], user["email"], user["id"])})
	return slices.Concat([]string{strings.ToUpper(method), path}, requestStatus(j, res), requestTook(j), who)
}

func readableJSON(j map[string]any) string {
	req := objectOf(j["req"])
	method := firstText(j["method"], req["method"])
	path := firstText(j["path"], j["url"], req["url"], req["path"])
	isRequest := method != "" && path != ""
	message := firstText(j["msg"], j["message"])
	keys := lo.Filter(slices.Sorted(maps.Keys(j)), func(k string, _ int) bool {
		v := j[k]
		return !contains(logQuietKeys, k) && !(isRequest && contains(logRequestKeys, k)) && v != nil && v != ""
	})
	fields := lo.Map(keys, func(k string, _ int) string { return k + "=" + logValue(j[k]) })
	return strings.Join(slices.Concat(requestWords(j, isRequest, method, path), messageWords(message, isRequest), fields), " ")
}

func requestWords(j map[string]any, isRequest bool, method, path string) []string {
	if !isRequest {
		return nil
	}
	return requestParts(j, method, path)
}

func messageWords(message string, isRequest bool) []string {
	if message == "" || (isRequest && contains(logGenericMessages, strings.ToLower(message))) {
		return nil
	}
	return []string{message}
}

func roundFor(ms float64) time.Duration {
	switch {
	case ms < 1:
		return time.Microsecond
	case ms < 1000:
		return time.Millisecond
	case ms < 10_000:
		return 10 * time.Millisecond
	default:
		return 100 * time.Millisecond
	}
}

func logValue(v any) string {
	switch t := v.(type) {
	case string:
		return quotedLogText(t)
	case map[string]any:
		if m, ok := t["message"].(string); ok && m != "" {
			return quotedLogText(errorText(t, m))
		}
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func errorText(t map[string]any, message string) string {
	kind, _ := t["type"].(string)
	name, _ := t["name"].(string)
	return strings.TrimPrefix(cmp.Or(kind, name)+": "+message, ": ")
}

func quotedLogText(s string) string {
	if strings.ContainsAny(s, " \t\n\"") {
		return strconv.Quote(s)
	}
	return s
}

func errorGroupsView(groups []api.ErrorGroup, now time.Time) tabledText {
	if len(groups) == 0 {
		return tabledText{Before: "Nothing has gone wrong. The app reports errors through SENTRY_DSN, which the platform sets for it.\n"}
	}
	rows := lo.Map(groups, func(g api.ErrorGroup, _ int) []string {
		return []string{g.ID, truncate(g.Title, 60), fmt.Sprint(g.Count), agoAt(g.LastSeen, now), g.Status}
	})
	return tabledText{
		Header: []string{"ID", "ERROR", "COUNT", "LAST SEEN", "STATUS"},
		Rows:   rows,
		After:  fmt.Sprintf("\nOpen one with whisk errors show %s: the stack, its request and recent occurrences.\n", groups[0].ID),
	}
}

func errorMark(resolve, ignore string) (id, status string, marking bool) {
	switch {
	case ignore != "":
		return ignore, "ignored", true
	case resolve != "":
		return resolve, "resolved", true
	}
	return "", "", false
}

func agoAt(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func logForwardingCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "forwarding",
		Short: "Where the org's logs are also sent, and how sending is going",
		Long: `Lists the org's own log services that every line of every app is also sent to (any HTTPS
endpoint, Datadog or an OpenTelemetry collector), with how sending is going. An owner adds and
removes them in the dashboard, on plans that include log forwarding.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func logForwardingTestCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "test <id>",
		Short: "Send one destination a test line now",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func logsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "logs",
		Short: "What the app printed",
		Long: `Reads the app's own lines. --grep takes free text, or field=value to match a field of a
JSON line; several terms all have to match. --since takes a duration (30m, 6h, 7d) or an RFC 3339
time. Values of declared secrets and platform credentials appear as [REDACTED:NAME]; values
under the manifest's env are plain configuration and appear as printed.

--json prints one object, {"org", "app", "lines": [{"at", "stream", "env", "line", "json"}]},
with "lines": [] when the window is empty; with -f it prints one such line object per line as it
arrives. --raw is for a person: each JSON line as the object the app wrote.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func errorGroupsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Aliases: []string{"explain"},
		Use:     "errors [CODE]",
		Short:   "Error groups the app reported, or the meaning of one platform error code",
		Long: `With no argument, the app's error groups: what broke, how often, and when it was last
seen. With a code (upper case, like BUILD_FAILED), the platform's explanation of that code and how
to fix it. whisk errors show <id> opens one group by the id the list shows: the stack, the request
it was in, and its recent occurrences.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}
