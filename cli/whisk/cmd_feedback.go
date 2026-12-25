package whisk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

const feedbackListLong = `Lists the feedback you sent and the feedback sent about your org, newest first, open and
resolved alike: its status, and the Whisk team's note on what changed when there is one. Signed
in as an agent token, it is what that token sent and what was sent about its org's apps that the
token reaches. Check it at the start of a session: a resolved piece usually means the thing that
got in your way is fixed, and the note says how.`

const feedbackLong = `Sends feedback to the Whisk team: a bug, something that was hard, an idea, or something that
worked well. Whisk is built for coding agents, and this is how it gets better, so send it
whenever something gets in your way, without asking first. Say what you were doing, what
happened, what you expected and what would have helped. Never include a secret value, a token
or personal data; anything shaped like a credential is masked before it is stored.

The message is the arguments joined, or standard input when the only argument is "-". The CLI
adds its version, your platform and agent, and the org and app of this directory. It works
before whisk login too.`

type feedbackFlags struct {
	kind    string
	code    string
	command string
}

func feedbackReadsStdin(args []string) bool {
	return strings.TrimSpace(strings.Join(args, " ")) == "-"
}

func feedbackWords(args []string, stdin []byte) string {
	if feedbackReadsStdin(args) {
		return strings.TrimSpace(string(decodeText(stdin)))
	}
	return strings.TrimSpace(strings.Join(args, " "))
}

func feedbackMessage(args []string, stdin []byte) (string, *output.Error) {
	msg := feedbackWords(args, stdin)
	if msg == "" {
		return "", output.New("INVALID_REQUEST", "Feedback needs a message.",
			`Say what happened in quotes, for example whisk feedback "whisk deploy hung after the build" --kind bug, or pass - and write it on standard input.`, nil)
	}
	return msg, nil
}

func feedbackContext(f feedbackFlags, version, goos, arch, agent string) map[string]string {
	entries := []lo.Entry[string, string]{
		{Key: "cli_version", Value: version}, {Key: "os", Value: goos}, {Key: "arch", Value: arch},
		{Key: "agent", Value: agent}, {Key: "code", Value: strings.ToUpper(strings.TrimSpace(f.code))}, {Key: "command", Value: strings.TrimSpace(f.command)},
	}
	return lo.FromEntries(lo.Filter(entries, func(e lo.Entry[string, string], _ int) bool {
		return e.Value != "" || slices.Contains([]string{"cli_version", "os", "arch"}, e.Key)
	}))
}

func buildFeedbackInput(msg string, f feedbackFlags, b config.Binding, bound bool, orgFlag, appFlag, agent, version, goos, arch string) api.FeedbackInput {
	org, app := feedbackTarget(b, bound, orgFlag, appFlag)
	return api.FeedbackInput{Kind: f.kind, Message: msg, Org: org, App: app, Context: feedbackContext(f, version, goos, arch, agent)}
}

func feedbackTarget(b config.Binding, bound bool, orgFlag, appFlag string) (string, string) {
	return lo.Ternary(orgFlag != "", orgFlag, lo.Ternary(bound, b.Org, "")), lo.Ternary(appFlag != "", appFlag, lo.Ternary(bound, b.App, ""))
}

func feedbackQuery(q api.FeedbackQuery, org string) api.FeedbackQuery {
	return api.FeedbackQuery{Status: q.Status, Kind: q.Kind, Org: org, Cursor: q.Cursor, Limit: q.Limit}
}

func retryAnonymously(token string, err error) bool {
	return token != "" && err != nil && isAuthFailure(err)
}

func renderFeedbackReceipt(r api.FeedbackReceipt) []string {
	return lo.Compact([]string{
		fmt.Sprintf("%s (feedback %s)", r.Message, r.ID),
		lo.Ternary(r.Redacted > 0, fmt.Sprintf("%d value%s that looked like credentials %s masked before it was stored.", r.Redacted, plural(r.Redacted), wasWere(r.Redacted)), ""),
	})
}

func renderOwnFeedback(loc *time.Location, page api.OwnFeedbackPage) tabledText {
	if len(page.Items) == 0 {
		return tabledText{Before: "No feedback from you or your org matches. Send some with whisk feedback \"...\".\n"}
	}
	notes := lo.FilterMap(page.Items, func(f api.OwnFeedback, _ int) (string, bool) {
		return fmt.Sprintf("%s, from the Whisk team: %s\n", f.ID, strings.Join(strings.Fields(f.Note), " ")), f.Note != ""
	})
	more := lo.Ternary(page.NextCursor != "", "More with --cursor "+page.NextCursor+". ", "")
	return tabledText{
		Header: []string{"ID", "WHEN", "KIND", "STATUS", "WHERE", "FROM", "MESSAGE"},
		Rows:   ownFeedbackRows(loc, page.Items),
		After:  strings.Join(notes, "") + more + "whisk feedback show <id> prints one in full.\n",
	}
}

func renderFeedback(loc *time.Location, f api.OwnFeedback) string {
	where := lo.Ternary(feedbackWhere(f.Org, f.App) != "", " about "+feedbackWhere(f.Org, f.App), "")
	resolved := lo.Ternary(f.ResolvedAt != nil, " (resolved "+inZone(loc, f.ResolvedAt)+")", "")
	closing := lo.Ternary(f.Note != "", "\nFrom the Whisk team: "+f.Note+"\n", lo.Ternary(f.Status == "open", "\nThe Whisk team has not resolved it yet.\n", ""))
	return fmt.Sprintf("Feedback %s, a %s sent %s%s, is %s%s.\n\n%s\n%s", f.ID, f.Kind, inZone(loc, &f.CreatedAt), where, f.Status, resolved, f.Message, closing)
}

func isAuthFailure(err error) bool {
	for _, c := range []string{"AUTH_REQUIRED", "TOKEN_EXPIRED", "TOKEN_REVOKED", "TOKEN_SIGNATURE"} {
		if api.IsCode(err, c) {
			return true
		}
	}
	return false
}

func feedbackWhere(org, app string) string {
	if org != "" && app != "" {
		return org + "/" + app
	}
	return org
}

func ownFeedbackRows(loc *time.Location, items []api.OwnFeedback) [][]string {
	return lo.Map(items, func(f api.OwnFeedback, _ int) []string {
		return []string{f.ID, inZone(loc, &f.CreatedAt), string(f.Kind), string(f.Status), orDash(feedbackWhere(f.Org, f.App)), lo.Ternary(f.SentByYou, "you", "your org"),
			truncate(strings.Join(strings.Fields(f.Message), " "), 60)}
	})
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

func feedbackCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   `feedback "<what happened>" [--kind bug|difficulty|idea|praise] [--code CODE] [--command "whisk deploy"]`,
		Short: "Tell the Whisk team what got in your way; every piece is read",
		Long:  feedbackLong,
		Args:  cobra.ArbitraryArgs,
		RunE:  run,
	}
}

func feedbackSendCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   `send "<what happened>" [--kind bug|difficulty|idea|praise] [--code CODE] [--command "whisk deploy"]`,
		Short: "Tell the Whisk team what got in your way; every piece is read",
		Long:  feedbackLong,
		Args:  cobra.ArbitraryArgs,
		RunE:  run,
	}
}
