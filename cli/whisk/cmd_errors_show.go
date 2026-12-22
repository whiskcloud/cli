package whisk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	werrors "github.com/whisk-run/contract/errors"
)

type errorsArg int

const (
	errorsArgCode errorsArg = iota
	errorsArgGroup
	errorsArgUnknown
)

func errorsArgOf(arg string) errorsArg {
	if _, ok := werrors.Lookup(strings.ToUpper(arg)); ok {
		return errorsArgCode
	}
	if len(arg) == 32 && strings.Trim(strings.ToLower(arg), "0123456789abcdef") == "" {
		return errorsArgGroup
	}
	return errorsArgUnknown
}

func notAnErrorCode(arg string) error {
	show := "whisk errors show " + arg
	return output.New("NOT_AN_ERROR_CODE", arg+" is an error group's id, not a platform error code.",
		"Run "+show+" to open the group: its stack, the request it was in and its recent occurrences. Platform error codes are upper snake case, like BUILD_FAILED.",
		map[string]any{"argument": arg, "show": show})
}

func errorShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Open one error group: its stack, the request it was in, and its recent occurrences",
		Long: `Opens one of the app's error groups by the id whisk errors lists: what the group is and how
often it happened, its newest occurrence with the stack that threw, the request id it was in
(which whisk traces show and whisk logs --grep open), and its recent occurrences.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func errorShowJSON(org, app, id string, s api.ErrorSample) map[string]any {
	group := lo.TernaryF(s.Group == nil, func() any { return map[string]any{"id": id} }, func() any { return s.Group })
	latest := map[string]any{"id": s.ID, "at": s.At, "message": s.Message, "request_id": s.RequestID, "frames": orEmpty(s.Frames), "tags": s.Tags}
	return map[string]any{"org": org, "app": app, "id": id, "group": group, "latest": latest, "request_id": s.RequestID, "recent": orEmpty(s.Recent)}
}

func errorShowLines(id string, s api.ErrorSample, now time.Time) []string {
	title, heading := errorHeading(id, s, now)
	message := lo.Ternary(s.Message != "" && s.Message != title, []string{"Message: " + s.Message}, nil)
	return slices.Concat(heading,
		[]string{"", fmt.Sprintf("Newest occurrence %s, %s (%s).", orDash(s.ID), agoAt(s.At, now), stamp(s.At))},
		message,
		[]string{errorRequestLine(s.RequestID), ""},
		stackLines(s.Frames),
		recentLines(s.Recent),
		[]string{"", errorNextStep(id, s.Group)})
}

func errorRequestLine(id string) string {
	if id == "" {
		return "Request: none recorded. Tag the error with request_id from the X-Whisk-Request-Id header, as the templates' error handlers do."
	}
	return fmt.Sprintf("Request: %s. Its trace: whisk traces show %s. Its log lines: whisk logs --grep %s.", id, id, id)
}

func errorHeading(id string, s api.ErrorSample, now time.Time) (string, []string) {
	g := s.Group
	if g == nil {
		return s.Message, []string{orWord(s.Message, "Error group "+id)}
	}
	title := cmp.Or(g.Title, s.Message)
	seen := fmt.Sprintf("Group %s, %s: %d time%s (%d user%s), first seen %s, last seen %s.", id, orWord(g.Status, "status unknown"),
		g.Count, plural(g.Count), g.Users, plural(g.Users), agoAt(g.FirstSeen, now), agoAt(g.LastSeen, now))
	where := lo.Ternary(g.Culprit != "", []string{"Where: " + g.Culprit}, nil)
	return title, slices.Concat([]string{title, seen}, where)
}

func stackLines(frames []api.ErrorFrame) []string {
	if len(frames) == 0 {
		return []string{"No stack: the error carried none."}
	}
	return slices.Concat([]string{"Stack, innermost last (> is the app's own code):"}, lo.Map(frames, func(f api.ErrorFrame, _ int) string {
		return "  " + lo.Ternary(f.InApp, ">", " ") + " " + frameText(f)
	}))
}

func recentLines(recent []api.ErrorOccurrence) []string {
	if len(recent) == 0 {
		return nil
	}
	return slices.Concat([]string{"", "Recent occurrences, newest first:"}, lo.Map(recent, func(o api.ErrorOccurrence, _ int) string {
		return fmt.Sprintf("  %-20s  %-26s  %s", stamp(o.At), orDash(o.RequestID), truncate(o.Message, 60))
	}))
}

func errorNextStep(id string, group *api.ErrorGroup) string {
	if group != nil && group.Status == "resolved" {
		return fmt.Sprintf("It is resolved: it comes back as unresolved if it happens again. whisk errors --ignore %s stops it showing.", id)
	}
	return fmt.Sprintf("Once it is fixed: whisk errors --resolve %s. To stop it showing: whisk errors --ignore %s.", id, id)
}

func frameText(f api.ErrorFrame) string {
	where := frameWhere(f)
	switch {
	case f.Function != "" && where != "":
		return f.Function + "  " + where
	case f.Function != "":
		return f.Function
	case where != "":
		return where
	}
	return "(a frame with no name)"
}

func frameWhere(f api.ErrorFrame) string {
	if f.File != "" && f.Line > 0 {
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	}
	return f.File
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format("2006-01-02 15:04:05Z")
}

func orWord(s, none string) string {
	if s == "" {
		return none
	}
	return s
}
