//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/webhook"

	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/contract/manifest"
)

func addWebhookEntry(path, name, preset, secret, handler string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, manifestMissing(path)
	}
	text, addedSecret, err := addWebhookEntryText(manifest.Parse, string(raw), name, preset, secret, handler)
	if err != nil {
		return false, err
	}
	return addedSecret, safefile.WriteFile(path, []byte(text), 0o644)
}

func webhooksCmd(s *session) *cobra.Command {
	webhooks := webhooksCommand()

	list := webhooksListCommand(s.listWebhooks)
	add := webhooksAddSub(s)
	events := webhooksEventsSub(s)
	replay := webhooksReplayCommand(s.replayWebhook)
	presets := webhooksPresetsCommand(s.listPresets)

	webhooks.AddCommand(list, add, events, replay, presets)
	return webhooks
}

func (s *session) listWebhooks(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	sources, err := client.ListWebhooks(s.ctx, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "webhooks": sources}, func(w io.Writer) { s.printBlocks(w, webhookListBlocks(sources)) })
	return nil
}

func webhooksAddSub(s *session) *cobra.Command {
	add := webhooksAddCommand(s.runWebhookAdd)
	add.Flags().String("preset", "", "how deliveries are verified: stripe, github, hmac, token…")
	add.Flags().String("secret", "", "name of the signing secret (not needed for the token preset)")
	add.Flags().String("handler", "", "route in this app that receives clean events; /hooks/<name> by default")
	return add
}

func (s *session) runWebhookAdd(cmd *cobra.Command, args []string) error {
	text := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
	return s.addWebhook(args[0], text("preset"), text("secret"), text("handler"))
}

func webhooksEventsSub(s *session) *cobra.Command {
	events := webhooksEventsCommand(s.listWebhookEvents)
	events.Flags().Int("limit", 20, "how many deliveries to show")
	return events
}

func (s *session) listWebhookEvents(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	source, err := s.askedSource(client, org, app, args)
	if err != nil {
		return err
	}
	limit, _ := cmd.Flags().GetInt("limit")
	list, err := client.WebhookEvents(s.ctx, org, app, source, limit)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "source": source, "events": list}, func(w io.Writer) { s.printBlocks(w, webhookEventBlocks(source, list, time.Local)) })
	return nil
}

func (s *session) askedSource(client *api.Client, org, app string, args []string) (string, error) {
	for _, name := range args {
		return name, nil
	}
	sources, err := client.ListWebhooks(s.ctx, org, app)
	if err != nil {
		return "", wrap(err)
	}
	return onlySource(sources)
}

func (s *session) replayWebhook(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	event, err := client.ReplayWebhookEvent(s.ctx, org, app, args[0], args[1])
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"event": event}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("Queued %s for delivery again. It keeps its id, so the app can recognise the repeat.", event.ID)}})
	})
	return nil
}

func (s *session) listPresets(cmd *cobra.Command, args []string) error {
	rows := presetRows(webhook.Presets())
	s.printer.Result(map[string]any{"presets": rows}, func(w io.Writer) { s.printBlocks(w, presetTable(rows)) })
	return nil
}

func (s *session) addWebhook(name, preset, secret, asked string) error {
	handler, err := webhookHandler(name, preset, secret, asked)
	if err != nil {
		return err
	}
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return err
	}
	if taken := webhookTaken(m, name); taken != nil {
		return taken
	}
	path := filepath.Join(s.env.Dir, "whisk.yaml")
	updated, err := addWebhookEntry(path, name, preset, secret, handler)
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"source": name, "preset": preset, "handler": handler, "secret": secret, "manifest": path, "secrets": updated},
		func(w io.Writer) { s.printBlocks(w, webhookAddedBlocks(name, handler, secret, updated)) })
	return nil
}
