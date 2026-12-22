package whisk

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/over"
)

type traceFilters struct {
	env, since, until, q string
	minMS                int64
	slowest              bool
	limit                int
}

func (f traceFilters) query() api.TraceQuery {
	return api.TraceQuery{Env: f.env, Since: f.since, Until: f.until, Q: f.q, MinMS: f.minMS, Sort: lo.Ternary(f.slowest, "slowest", "recent"), Limit: f.limit}
}

func tracesView(loc *time.Location, items []api.TraceSummary) tabledText {
	if len(items) == 0 {
		return tabledText{Before: "No traces in that window. The platform sets OTEL_EXPORTER_OTLP_TRACES_ENDPOINT for the app; once the app starts OpenTelemetry with it, every request it serves appears here.\n"}
	}
	rows := lo.Map(items, func(t api.TraceSummary, _ int) []string { return traceRow(loc, t) })
	return tabledText{Header: []string{"TIME", "DURATION", "STATUS", "REQUEST", "SPANS", "ERRORS", "REQUEST ID"}, Rows: rows}
}

func parseMinMS(v string) (int64, error) {
	if v == "" {
		return 0, nil
	}
	bad := output.New("INVALID_REQUEST", fmt.Sprintf("--min takes a duration such as 500ms or 2s; %q is not one.", v),
		"Pass --min with a number and a unit (ms, s, m), such as --min 500ms.", map[string]any{"min": v})
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, bad
		}
		return int64(math.Ceil(n)), nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, bad
	}
	return int64(math.Ceil(float64(d) / float64(time.Millisecond))), nil
}

func normalizeTraceID(id string) (string, error) {
	switch {
	case len(id) == 32 && strings.Trim(strings.ToLower(id), "0123456789abcdef") == "":
		return strings.ToLower(id), nil
	case len(id) == 26 && strings.Trim(strings.ToUpper(id), "0123456789ABCDEFGHJKMNPQRSTVWXYZ") == "":
		return strings.ToUpper(id), nil
	}
	return "", output.New("INVALID_REQUEST", fmt.Sprintf("%q is neither a trace id nor a request id.", id),
		"Pass the 32 hex character trace id from whisk traces, or the 26 character request id from a log line's request_id or the X-Whisk-Request-Id header.", map[string]any{"id": id})
}

func traceRow(loc *time.Location, t api.TraceSummary) []string {
	status := lo.Ternary(t.StatusCode > 0, strconv.Itoa(t.StatusCode), "-")
	return []string{
		t.StartedAt.In(loc).Format("01-02 15:04:05"),
		formatMS(t.DurationMS),
		status,
		truncate(traceRequest(t), 60),
		strconv.Itoa(t.Spans),
		strconv.Itoa(t.Errors),
		t.RequestID,
	}
}

func traceRequest(t api.TraceSummary) string {
	switch {
	case t.Method != "" && t.Path != "":
		return t.Method + " " + t.Path
	case t.Path != "":
		return t.Path
	case t.Name != "":
		return t.Name
	}
	return "-"
}

func usageNote(u api.TraceUsage) string {
	if u.Limit <= 0 || u.SpansToday < u.Limit {
		return ""
	}
	return fmt.Sprintf("The app has sent %s spans today, its daily limit of %s; spans past it are dropped until midnight UTC.",
		thousands(int(u.SpansToday)), thousands(int(u.Limit)))
}

func thousands(n int) string {
	signed := strconv.Itoa(n)
	digits := strings.TrimPrefix(signed, "-")
	first := (len(digits)-1)%3 + 1
	rest := lo.Times((len(digits)-first)/3, func(i int) string { return digits[first+3*i : first+3*i+3] })
	return signed[:len(signed)-len(digits)] + strings.Join(slices.Concat([]string{digits[:first]}, rest), ",")
}

func formatMS(ms float64) string {
	switch {
	case ms < 0:
		return "0ms"
	case ms < 10:
		return strconv.FormatFloat(roundTo(ms, 2), 'f', -1, 64) + "ms"
	case ms < 100:
		return strconv.FormatFloat(roundTo(ms, 1), 'f', -1, 64) + "ms"
	case ms < 1000:
		return strconv.FormatFloat(math.Round(ms), 'f', -1, 64) + "ms"
	}
	return strconv.FormatFloat(roundTo(ms/1000, 2), 'f', -1, 64) + "s"
}

func roundTo(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

const waterfallWidth = 24

type spanRow struct {
	Span  api.Span
	Depth int
}

func spanTree(spans []api.Span) []spanRow {
	known := lo.SliceToMap(spans, func(sp api.Span) (string, bool) { return sp.SpanID, true })
	rooted := lo.Map(spans, func(sp api.Span, _ int) bool {
		return sp.ParentSpanID == "" || sp.ParentSpanID == sp.SpanID || !known[sp.ParentSpanID]
	})
	indexes := lo.Range(len(spans))
	roots := lo.Filter(indexes, func(i, _ int) bool { return rooted[i] })
	children := lo.GroupBy(lo.Reject(indexes, func(i, _ int) bool { return rooted[i] }), func(i int) string { return spans[i].ParentSpanID })
	return preorder(spans, slices.Concat(roots, indexes), children)
}

type spanFrame struct {
	at    int
	depth int
	below *spanFrame
}

type spanWalk struct {
	stack *spanFrame
	seen  []uint64
}

func preorder(spans []api.Span, starts []int, children map[string][]int) []spanRow {
	first := spanWalk{stack: stacked(nil, starts, 0), seen: make([]uint64, len(spans)/64+1)}
	return over.Unfold(first, func(w spanWalk) (spanRow, spanWalk, bool) {
		top := over.While(w.stack, func(f *spanFrame) bool { return f != nil && visited(w.seen, f.at) }, func(f *spanFrame) *spanFrame { return f.below })
		if top == nil {
			return spanRow{}, w, false
		}
		rest := spanWalk{stack: stacked(top.below, children[spans[top.at].SpanID], top.depth+1), seen: visiting(w.seen, top.at)}
		return spanRow{Span: spans[top.at], Depth: top.depth}, rest, true
	})
}

func stacked(below *spanFrame, spans []int, depth int) *spanFrame {
	return lo.ReduceRight(spans, func(under *spanFrame, at int, _ int) *spanFrame {
		return &spanFrame{at: at, depth: depth, below: under}
	}, below)
}

func visited(seen []uint64, i int) bool { return seen[i/64]&(1<<(i%64)) != 0 }

func visiting(seen []uint64, i int) []uint64 {
	return slices.Concat(seen[:i/64], []uint64{seen[i/64] | 1<<(i%64)}, seen[i/64+1:])
}

func spanBar(offsetMS, durationMS, totalMS float64, width int) string {
	if width <= 0 {
		return ""
	}
	at, long := barSpan(offsetMS, durationMS, totalMS, width)
	start := max(0, min(at, width-1))
	length := max(1, min(long, width-start))
	return "[" + strings.Repeat(" ", start) + strings.Repeat("=", length) + strings.Repeat(" ", width-start-length) + "]"
}

func barSpan(offsetMS, durationMS, totalMS float64, width int) (int, int) {
	if totalMS > 0 {
		return int(math.Floor(offsetMS / totalMS * float64(width))), int(math.Round(durationMS / totalMS * float64(width)))
	}
	return 0, 1
}

func traceTotalMS(t api.Trace) float64 {
	return lo.Reduce(t.Spans, func(total float64, sp api.Span, _ int) float64 { return math.Max(total, sp.OffsetMS+sp.DurationMS) }, t.DurationMS)
}

func spanProblems(sp api.Span) []string {
	return slices.Concat(statusProblems(sp.StatusMessage), lo.FlatMap(sp.Events, func(ev api.SpanEvent, _ int) []string { return exceptionLines(ev) }))
}

func statusProblems(message string) []string {
	if message == "" {
		return nil
	}
	return []string{"error: " + oneLine(message)}
}

func exceptionLines(ev api.SpanEvent) []string {
	if ev.Name != "exception" {
		return nil
	}
	msg, _ := ev.Attributes["exception.message"].(string)
	typ, _ := ev.Attributes["exception.type"].(string)
	switch {
	case typ != "" && msg != "":
		return []string{"exception: " + oneLine(typ+": "+msg)}
	case msg != "" || typ != "":
		return []string{"exception: " + oneLine(msg+typ)}
	}
	return nil
}

func oneLine(s string) string {
	return truncate(strings.Join(strings.Fields(s), " "), 200)
}

func renderTrace(loc *time.Location, t api.Trace, width int) []string {
	errs := lo.CountBy(t.Spans, func(sp api.Span) bool { return sp.Status == "error" })
	head := []string{
		fmt.Sprintf("Trace %s  request %s  %s", t.TraceID, t.RequestID, t.Env),
		fmt.Sprintf("%s  %s  %d spans, %d errors", t.StartedAt.In(loc).Format("2006-01-02 15:04:05"), formatMS(t.DurationMS), len(t.Spans), errs),
	}
	if len(t.Spans) == 0 {
		return slices.Concat(head, []string{"", "No spans of this trace are kept."})
	}
	services := len(lo.Uniq(lo.Map(t.Spans, func(sp api.Span, _ int) string { return sp.Service })))
	total := traceTotalMS(t)
	waterfall := lo.FlatMap(spanTree(t.Spans), func(r spanRow, _ int) []string { return spanLines(r, total, width, services > 1) })
	more := lo.Ternary(t.Truncated, []string{"", "The trace has more spans than are shown; the first 2000 by start time are kept."}, nil)
	return slices.Concat(head, []string{""}, waterfall, more)
}

func spanLines(r spanRow, total float64, width int, several bool) []string {
	sp := r.Span
	mark := lo.Ternary(sp.Status == "error", "x", " ")
	indent := strings.Repeat("  ", r.Depth)
	name := sp.Name + lo.Ternary(several && sp.Service != "", "  ("+sp.Service+")", "")
	head := fmt.Sprintf("%9s %9s  %s %s %s", "+"+formatMS(sp.OffsetMS), formatMS(sp.DurationMS), spanBar(sp.OffsetMS, sp.DurationMS, total, width), mark, indent)
	if sp.Status != "error" {
		return []string{head + name}
	}
	pad := strings.Repeat(" ", len(head)+2)
	return slices.Concat([]string{head + name}, lo.Map(spanProblems(sp), func(p string, _ int) string { return pad + p }))
}

func tracesCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "traces",
		Short: "Where the app's time went, request by request",
		Long: `Lists the traces the app sent: when, how long, the status code, the request, how many spans
and how many of them failed, and the request id. The platform points the app's OpenTelemetry SDK
at Whisk; a trace's id is the request's X-Whisk-Request-Id, so a log line's request_id opens it
with whisk traces show. --since and --until take a duration (30m, 6h, 7d) or an RFC 3339 time.
--slowest sorts by duration, --min keeps traces at least that long (500ms, 2s), --q matches the
request's name or path. Traces are kept 7 days.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}
