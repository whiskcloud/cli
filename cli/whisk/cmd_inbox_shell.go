//purity:shell

package whisk

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/inbound"

	"github.com/whisk-run/contract/run/runhttp"
)

func sendToStub(ctx context.Context, url string, raw []byte) (map[string]any, error) {
	limited, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := runhttp.Client(30 * time.Second).Do(req)
	if err != nil {
		return nil, stubDown(url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	reply, bad := stubReply(url, resp.StatusCode, body)
	if bad != nil {
		return nil, bad
	}
	return reply, nil
}

func inboxCmd(s *session) *cobra.Command {
	inbox := inboxCommand(s.showInbox)
	domains := inboxDomainsCmd(s)
	send := inboxSendSub(s)
	inbox.AddCommand(domains, send)
	return inbox
}

func (s *session) showInbox(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	in, err := api.Call(s.ctx, client, endpoints.GetInbox, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "inbox": in}, func(w io.Writer) { s.printBlocks(w, inboxBlocks(in, time.Local)) })
	return nil
}

func inboxDomainsCmd(s *session) *cobra.Command {
	domains := inboxDomainsCommand()
	add := inboxAddCommand(s.addInboxDomain)
	verify := inboxVerifyCommand(s.verifyInboxDomain)
	remove := inboxRemoveCommand(s.removeInboxDomain)
	domains.AddCommand(add, verify, remove)
	return domains
}

func (s *session) addInboxDomain(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := client.AddInboxDomain(s.ctx, org, app, args[0])
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "domain": d}, func(w io.Writer) { s.printBlocks(w, inboxDomainBlocks(d)) })
	return nil
}

func (s *session) verifyInboxDomain(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := api.Call(s.ctx, client, endpoints.VerifyInboxDomain, org, app, args[0])
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "domain": d}, func(w io.Writer) { s.printBlocks(w, inboxDomainBlocks(d)) })
	return nil
}

func (s *session) removeInboxDomain(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	if err := api.Exec(s.ctx, client, endpoints.DeleteInboxDomain, org, app, args[0]); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "removed": args[0]}, func(w io.Writer) { s.printBlocks(w, []reportBlock{{Text: inboxDomainRemoved(args[0])}}) })
	return nil
}

func inboxSendSub(s *session) *cobra.Command {
	send := inboxSendCommand(s.runInboxSend)
	f := send.Flags()
	f.Int("port", 3000, "the edge port whisk dev was started with; the stub's api is port+1")
	f.String("from", "Test sender <sender@example.com>", "From of a composed message")
	f.String("to", "", "To of a composed message; the app's local address by default")
	f.String("subject", "Test message", "Subject of a composed message")
	f.String("text", "This is a test message from whisk inbox send.", "plain text body of a composed message")
	f.String("attach", "", "a file to attach to a composed message")
	return send
}

func (s *session) runInboxSend(cmd *cobra.Command, args []string) error {
	text := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
	port, _ := cmd.Flags().GetInt("port")
	return s.sendTestMessage(args, port, testMessage{From: text("from"), To: text("to"), Subject: text("subject"), Text: text("text"), Attach: text("attach")})
}

func (s *session) sendTestMessage(args []string, port int, msg testMessage) error {
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return err
	}
	if m.Inbox == nil {
		return inboxNotDeclared(m.Name)
	}
	saved := len(args) == 1
	raw, err := s.messageBytes(saved, args, lo.CoalesceOrEmpty(msg.To, inbound.Address(m.Name, "dev", "in.localhost")), msg)
	if err != nil {
		return err
	}
	got, err := sendToStub(s.ctx, fmt.Sprintf("http://127.0.0.1:%d/v1/stub/inbox", port+1), raw)
	if err != nil {
		return err
	}
	s.printer.Result(got, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: stubDelivery(got, m.Inbox.Handler)}})
	})
	return nil
}

func (s *session) messageBytes(saved bool, args []string, to string, msg testMessage) ([]byte, error) {
	if saved {
		return readCapped(args[0], inbound.MaxMessageBytes)
	}
	file, err := readAttachment(msg.Attach)
	if err != nil {
		return nil, err
	}
	return composeMessage(msg.From, to, msg.Subject, msg.Text, msg.Attach, file, time.Now()), nil
}

func readAttachment(path string) ([]byte, error) {
	none := path == ""
	if none {
		return nil, nil
	}
	return readCapped(path, inbound.MaxMessageBytes)
}

func readCapped(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, unreadableMessage(path, err)
	}
	if refused := oversized(path, info.Size(), limit); refused != nil {
		return nil, refused
	}
	return os.ReadFile(path)
}
