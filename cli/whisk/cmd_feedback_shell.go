//purity:shell

package whisk

import (
	"io"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/contract/endpoints"
)

func feedbackCmd(s *session) *cobra.Command {
	root := &cobra.Command{
		Use:   `feedback "<what happened>" [--kind bug|difficulty|idea|praise] [--code CODE] [--command "whisk deploy"]`,
		Short: "Tell the Whisk team what got in your way; every piece is read",
		Long:  feedbackLong,
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendFeedback(s, feedbackFlagsOf(cmd.Flags()), args)
		},
	}
	bindFeedbackFlags(root)

	send := &cobra.Command{
		Use:   `send "<what happened>" [--kind bug|difficulty|idea|praise] [--code CODE] [--command "whisk deploy"]`,
		Short: "Tell the Whisk team what got in your way; every piece is read",
		Long:  feedbackLong,
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return sendFeedback(s, feedbackFlagsOf(cmd.Flags()), args)
		},
	}
	bindFeedbackFlags(send)

	q := newFeedbackQuery()
	list := feedbackListCmd(s, q)
	list.Flags().StringVar(&q.Status, "status", "", "open, resolved or all (default all)")
	list.Flags().StringVar(&q.Kind, "kind", "", "bug, difficulty, idea or praise")
	list.Flags().IntVar(&q.Limit, "limit", 0, "how many, up to 200 (default 50)")
	list.Flags().StringVar(&q.Cursor, "cursor", "", "the next_cursor of the previous page")

	show := &cobra.Command{
		Use:   "show <id>",
		Short: "See one piece of feedback you sent: where it stands and what the Whisk team said",
		Args:  cobra.ExactArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return showFeedback(s, strings.TrimSpace(args[0])) },
	}

	root.AddCommand(send, list, show)
	root.AddCommand(privateFeedbackCmds(s, list, q)...)
	return root
}

func listFeedback(s *session, q api.FeedbackQuery) error {
	client, _, err := s.client()
	if err != nil {
		return err
	}
	page, err := client.ListOwnFeedback(s.ctx, feedbackQuery(q, s.orgFlag))
	if err != nil {
		return wrap(err)
	}
	view := renderOwnFeedback(localZone(), page)
	s.printer.Result(map[string]any{"items": page.Items, "next_cursor": page.NextCursor}, func(w io.Writer) { s.printTabled(w, view) })
	return nil
}

func showFeedback(s *session, id string) error {
	client, _, err := s.client()
	if err != nil {
		client = s.anonymousClient()
	}
	f, err := api.Call(s.ctx, client, endpoints.ShowFeedback, id)
	retry := retryAnonymously(client.Token != "", err)
	if retry {
		f, err = api.Call(s.ctx, s.anonymousClient(), endpoints.ShowFeedback, id)
	}
	if err != nil {
		return wrap(err)
	}
	text := renderFeedback(localZone(), f)
	s.printer.Result(map[string]any{"id": f.ID, "kind": f.Kind, "message": f.Message, "status": f.Status, "org": f.Org, "app": f.App,
		"sent_by_you": f.SentByYou, "context": f.Context, "redacted": f.Redacted, "created_at": f.CreatedAt, "resolved_at": f.ResolvedAt,
		"note": f.Note}, func(w io.Writer) { _, _ = io.WriteString(w, text) })
	return nil
}

func bindFeedbackFlags(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().String("kind", "", "bug, difficulty (default), idea or praise")
	cmd.Flags().String("code", "", "the error code you met, such as HEALTH_CHECK_FAILED")
	cmd.Flags().String("command", "", `the command you ran, such as "whisk deploy"`)
	return cmd
}

func newFeedbackQuery() *api.FeedbackQuery { return &api.FeedbackQuery{} }

func feedbackListCmd(s *session, q *api.FeedbackQuery) *cobra.Command {
	return &cobra.Command{
		Use:   "list [--status open|resolved|all] [--kind bug] [--org slug] [--limit 50] [--cursor id]",
		Short: "See the feedback you and your org sent, where each stands and what the Whisk team said",
		Long:  feedbackListLong,
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return listFeedback(s, *q) },
	}
}

func feedbackFlagsOf(fs *pflag.FlagSet) feedbackFlags {
	text := func(name string) string { v, _ := fs.GetString(name); return v }
	return feedbackFlags{kind: text("kind"), code: text("code"), command: text("command")}
}

func (s *session) feedbackStdin(args []string) ([]byte, error) {
	reads := feedbackReadsStdin(args)
	if !reads {
		return nil, nil
	}
	return io.ReadAll(io.LimitReader(s.env.Stdin, 64<<10))
}

func sendFeedback(s *session, f feedbackFlags, args []string) error {
	stdin, err := s.feedbackStdin(args)
	if err != nil {
		return err
	}
	msg, bad := feedbackMessage(args, stdin)
	if bad != nil {
		return bad
	}
	b, bound, _ := config.LoadBinding(s.env.Dir)
	in := buildFeedbackInput(msg, f, b, bound, s.orgFlag, s.appFlag, s.env.Getenv("WHISK_AGENT"), Version, runtime.GOOS, runtime.GOARCH)
	client, _, err := s.client()
	if err != nil {
		client = s.anonymousClient()
	}
	receipt, err := client.SendFeedback(s.ctx, in)
	retry := retryAnonymously(client.Token != "", err)
	if retry {
		receipt, err = s.anonymousClient().SendFeedback(s.ctx, in)
	}
	if err != nil {
		return wrap(err)
	}
	lines := renderFeedbackReceipt(receipt)
	s.printer.Result(map[string]any{"id": receipt.ID, "kind": receipt.Kind, "org": receipt.Org, "app": receipt.App,
		"redacted": receipt.Redacted, "created_at": receipt.CreatedAt, "message": receipt.Message}, func(w io.Writer) {
		_, _ = io.WriteString(w, strings.Join(lines, "\n")+"\n")
	})
	return nil
}
