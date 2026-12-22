package whisk

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/inbound"
)

func inboxCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "inbox",
		Short: "The app's email address and the messages it received",
		Long: `Shows the address mail for the app goes to, the business's own receiving domains, and the
latest messages with how their delivery went. Declare the inbox in whisk.yaml first:

  inbox:
    handler: /inbound/email
    allow_from: ["@lab.example"]

Each message is stored with its original and attachments in the app's storage and delivered to the
handler like a webhook: whisk webhooks events inbox lists them and whisk webhooks replay inbox <id>
sends one again.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func inboxDomainsCommand() *cobra.Command {
	return &cobra.Command{Use: "domains", Short: "A business's own domain whose mail reaches this app"}
}

func inboxAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <domain>",
		Short: "Receive mail at a domain of the business's own, such as results.yourbusiness.com",
		Long: `Registers the domain for receiving and prints the MX record to publish. Use a subdomain that
receives no other mail: its MX points at Whisk's provider, so mail to any address at it reaches
this app. Run whisk inbox domains verify <id> once the record is published.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func inboxVerifyCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "verify <id>",
		Short: "Check a receiving domain's records; it stays pending until they are published",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func inboxRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <id>",
		Short: "Stop a receiving domain reaching this app (by id, from whisk inbox)",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func inboxSendCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "send [message.eml]",
		Short: "Send a test message to the app running under whisk dev",
		Long: `Hands a message to the local stub's inbox, which stores it and delivers it to the inbox handler
the way the platform does. Pass a saved .eml file, or compose one with the flags:

  whisk inbox send results.eml
  whisk inbox send --from results@lab.example --subject "Batch 7" --text "See attached." --attach b7.pdf

It never sends real mail; to reach the deployed app, send mail to the address whisk inbox prints.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func inboxBlocks(in api.Inbox, loc *time.Location) []reportBlock {
	if !in.Declared {
		return []reportBlock{{Text: "This app has no inbox. Add inbox: with handler: /inbound/email to whisk.yaml and push."}}
	}
	return slices.Concat(
		[]reportBlock{{Text: "Address: " + in.Address + "\nHandler: " + in.Handler}, {Text: acceptsLine(in.AllowFrom)}},
		reachNotes(in),
		inboxDomainList(in.Domains),
		[]reportBlock{{}},
		recentMessages(in.Recent, loc),
	)
}

func acceptsLine(from []string) string {
	if len(from) > 0 {
		return "Accepts mail from: " + strings.Join(from, ", ")
	}
	return "Accepts mail from: anyone"
}

func reachNotes(in api.Inbox) []reportBlock {
	switch {
	case !in.Available:
		return []reportBlock{{Text: "Whisk is not set up to receive email yet, so nothing reaches this address for now."}}
	case !in.Included:
		return []reportBlock{{Text: "This business's plan does not include an inbox, so mail to this address is dropped. Team and above include one."}}
	}
	return nil
}

func inboxDomainList(domains []api.InboxDomain) []reportBlock {
	if len(domains) == 0 {
		return nil
	}
	return []reportBlock{{}, {Header: []string{"DOMAIN ID", "DOMAIN", "STATUS"}, Rows: lo.Map(domains, func(d api.InboxDomain, _ int) []string {
		return []string{d.ID, d.Domain, string(d.Status)}
	})}}
}

func recentMessages(recent []apitypes.InboxMessage, loc *time.Location) []reportBlock {
	if len(recent) == 0 {
		return []reportBlock{{Text: "No messages yet."}}
	}
	return []reportBlock{{Header: []string{"MESSAGE", "RECEIVED", "FROM", "SUBJECT", "DELIVERY"}, Rows: lo.Map(recent, func(m apitypes.InboxMessage, _ int) []string {
		return []string{m.ID, m.ReceivedAt.In(loc).Format(time.RFC3339), m.From, m.Subject, messageStatus(m)}
	})}}
}

func messageStatus(m apitypes.InboxMessage) string {
	if m.Reason != "" {
		return string(m.Status) + " (" + m.Reason + ")"
	}
	return string(m.Status)
}

func inboxDomainBlocks(d api.InboxDomain) []reportBlock {
	if d.Status == "verified" {
		return []reportBlock{{Text: d.Domain + " is verified: mail to any address at it reaches this app."}}
	}
	return []reportBlock{
		{Text: fmt.Sprintf("Publish these DNS records for %s, then run whisk inbox domains verify %s:", d.Domain, d.ID)},
		{Header: []string{"TYPE", "NAME", "VALUE"}, Rows: lo.Map(d.DNSRecords, func(r apitypes.DNSRecord, _ int) []string {
			return []string{r.Type, r.Name, r.Value}
		})},
	}
}

func inboxDomainRemoved(id string) string {
	return fmt.Sprintf("Removed %s. Mail to it no longer reaches the app; remove its MX record too.", id)
}

type testMessage struct {
	From    string
	To      string
	Subject string
	Text    string
	Attach  string
}

func inboxNotDeclared(app string) error {
	return output.New("INBOX_NOT_DECLARED", app+" declares no inbox, so it receives no email.",
		"Add inbox: with handler: /inbound/email (the route that receives each message) to whisk.yaml and restart whisk dev.", map[string]any{"app": app})
}

func stubDelivery(got map[string]any, handler string) string {
	if delivered, _ := got["delivered"].(bool); delivered {
		return fmt.Sprintf("Stored message %v and queued it for %s. Its original is at %v.", got["id"], handler, rawKey(got))
	}
	return fmt.Sprintf("Message %v was kept but not delivered: %v.", got["id"], got["reason"])
}

func unreadableMessage(path string, err error) error {
	return output.New("INVALID_REQUEST", path+" cannot be read: "+err.Error(), "Pass the path of a file that exists.", map[string]any{"path": path})
}

func oversized(path string, size, limit int64) error {
	if size <= limit {
		return nil
	}
	return output.New("INVALID_REQUEST", fmt.Sprintf("%s is %d bytes; a message is at most %d.", path, size, limit),
		"Send a smaller message; the platform drops larger ones too.", map[string]any{"path": path, "limit_bytes": limit})
}

func composeMessage(from, to, subject, text, filename string, file []byte, now time.Time) []byte {
	head := messageHeader("From", from) +
		messageHeader("To", to) +
		messageHeader("Subject", subject) +
		messageHeader("Date", now.UTC().Format(time.RFC1123Z)) +
		messageHeader("Message-ID", fmt.Sprintf("<%d.whisk-inbox-send@localhost>", now.UnixNano())) +
		messageHeader("MIME-Version", "1.0")
	if file == nil {
		return []byte(head + messageHeader("Content-Type", "text/plain; charset=utf-8") + "\r\n" + text + "\r\n")
	}
	const boundary = "whisk-inbox-send"
	return []byte(strings.Join([]string{
		head,
		messageHeader("Content-Type", "multipart/mixed; boundary="+boundary),
		"\r\n--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + text + "\r\n",
		"--" + boundary + "\r\nContent-Type: application/octet-stream\r\n",
		"Content-Disposition: attachment; filename=\"" + inbound.SafeName(baseName(filename)) + "\"\r\nContent-Transfer-Encoding: base64\r\n\r\n",
		base64Lines(file),
		"--" + boundary + "--\r\n",
	}, ""))
}

func messageHeader(k, v string) string {
	return k + ": " + strings.ReplaceAll(strings.ReplaceAll(v, "\r", " "), "\n", " ") + "\r\n"
}

func base64Lines(data []byte) string {
	return strings.Join(lo.ChunkString(base64.StdEncoding.EncodeToString(data), 76), "\r\n") + "\r\n"
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func stubDown(url string, err error) *output.Error {
	return output.New("DEV_NOT_RUNNING", "Nothing answered at "+url+": "+err.Error(),
		"Start the app with whisk dev in another terminal, or pass --port with the port it was started on.", map[string]any{"url": url})
}

func stubReply(url string, status int, body []byte) (map[string]any, *output.Error) {
	if status >= 300 {
		var e struct {
			Error struct {
				Code    string         `json:"code"`
				Message string         `json:"message"`
				Fix     string         `json:"fix"`
				Details map[string]any `json:"details"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error.Code != "" {
			return nil, output.New(e.Error.Code, e.Error.Message, e.Error.Fix, e.Error.Details)
		}
		return nil, output.New("DEV_NOT_RUNNING", fmt.Sprintf("%s answered %d, not the stub's inbox.", url, status),
			"Check that whisk dev is running for this app, and pass --port with the port it was started on.", map[string]any{"url": url, "status": status})
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, output.New("DEV_NOT_RUNNING", url+" did not answer as the stub's inbox does.",
			"Check that whisk dev is running for this app, and pass --port with the port it was started on.", map[string]any{"url": url})
	}
	return lo.Ternary(out == nil, map[string]any{}, out), nil
}

func rawKey(got map[string]any) any {
	if r, ok := got["raw"].(map[string]any); ok {
		return r["key"]
	}
	return "-"
}
