package whisk

import (
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
)

func emailCommand() *cobra.Command {
	return &cobra.Command{Use: "email", Short: "The mail the app sends"}
}

func emailStatusCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "status <id>",
		Short: "What became of a message the app sent: sent, delayed, delivered, failed, bounced or complained",
		Long: `Reads what became of a message by the id POST .../email/send answered, for the bound app:
its status, the provider's words for it (a bounce's reason, a delay's kind) and each step with its
time. delivered means the receiving server accepted the message; whether it went to the inbox or
the spam folder cannot be known, and only a complaint (the recipient marked it as spam) is
reported. A message's delivery is kept 30 days.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func emailHeldCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "held [id]",
		Short: "The mail the app's previews held from everyone outside the team, or one message opened",
		Long: `A preview sends email only to the business's members. A message to anyone else is held: not
sent, and kept here for the team for 7 days, or until the preview is gone, so a sign-in code or an
order email can be read without mailing a customer. With no id it lists them, newest first
(--env narrows to one preview); with an id it shows the message, its text, or its HTML with
--html.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func heldTarget(args []string) (string, bool) {
	return lo.FirstOr(args, ""), len(args) == 1
}

func heldEmailsBlocks(items []apitypes.HeldEmail, loc *time.Location) []reportBlock {
	rows := lo.Map(items, func(m apitypes.HeldEmail, _ int) []string {
		return []string{m.ID, m.KeptAt.In(loc).Format(time.DateTime), m.Environment, strings.Join(m.Held, ", "), m.Subject}
	})
	return lo.Ternary(len(items) == 0,
		[]reportBlock{{Text: "No preview has held any mail in the last 7 days."}},
		[]reportBlock{{Header: []string{"ID", "HELD", "PREVIEW", "TO", "SUBJECT"}, Rows: rows}, {Gap: true, Text: "Open one with whisk email held <id>."}})
}

func heldEmailBlocks(m apitypes.HeldEmail, html bool, loc *time.Location) []reportBlock {
	head := fmt.Sprintf("From:    %s\nTo:      %s (held, not sent)\nSubject: %s\nPreview: %s, %s", m.From, strings.Join(m.Held, ", "),
		m.Subject, m.Environment, m.KeptAt.In(loc).Format(time.DateTime))
	attachments := lo.Ternary(m.Attachments > 0, fmt.Sprintf("\nAttachments: %d, not kept", m.Attachments), "")
	body := lo.Ternary(html || m.Text == "", m.HTML, m.Text)
	return []reportBlock{{Text: head + attachments}, {Gap: true, Text: body}}
}

var emailSendSays = map[apitypes.EmailSendStatus]string{
	apitypes.EmailSendSent:       "sent: the provider took it and has said nothing since",
	apitypes.EmailSendDelayed:    "delayed: the receiving server has not accepted it yet; the provider keeps trying",
	apitypes.EmailSendDelivered:  "delivered: the receiving server accepted it (inbox or spam folder cannot be known)",
	apitypes.EmailSendFailed:     "failed: the provider could not send it",
	apitypes.EmailSendBounced:    "bounced: the receiving server refused it; stop mailing this address",
	apitypes.EmailSendComplained: "complained: the recipient marked it as spam; stop mailing this address",
}

func emailSendBlocks(send apitypes.EmailSend, loc *time.Location) []reportBlock {
	says := lo.ValueOr(emailSendSays, send.Status, string(send.Status))
	first := fmt.Sprintf("%s %s", send.ID, says)
	detail := lo.Ternary(send.Detail != "", "\nDetail: "+send.Detail, "")
	rows := lo.Map(send.Events, func(e apitypes.EmailSendEvent, _ int) []string {
		return []string{e.At.In(loc).Format(time.DateTime), string(e.Status)}
	})
	return lo.Ternary(len(rows) == 0,
		[]reportBlock{{Text: first + detail}},
		[]reportBlock{{Text: first + detail}, {Gap: true, Header: []string{"AT", "STATUS"}, Rows: rows}})
}
