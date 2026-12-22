package whisk

import (
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/dev"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func unknownSource(app, name string, sources []api.Source) error {
	return output.New("WEBHOOK_SOURCE_UNKNOWN",
		app+" has no webhook source called "+name+".",
		"Run whisk webhooks list to see the app's sources, or declare one under webhooks: in whisk.yaml.",
		map[string]any{"source": name, "known": sourceNames(sources)})
}

func deliveries(events []api.WebhookEvent) []dev.Delivery {
	return lo.Map(events, func(e api.WebhookEvent, _ int) dev.Delivery {
		return dev.Delivery{ID: e.ID, ReceivedAt: e.ReceivedAt, Verified: e.Verified, Headers: e.Headers, Body: e.Body}
	})
}

func findSource(sources []api.Source, name string) (api.Source, bool) {
	for _, s := range sources {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return api.Source{}, false
}

func sourceNames(sources []api.Source) []string {
	return lo.Map(sources, func(s api.Source, _ int) string { return s.Name })
}

func tunnelCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "tunnel <source>",
		Short: "Forward a webhook source's deliveries to the app running here",
		Long: `Prints the URL to paste into the provider and, for an hour, forwards every verified delivery
the platform records for that source to the local gate — the same body, the provider's own
headers, and the same X-Whisk-Webhook-Id the deployed app receives. Deliveries are replayed from
the platform's record, so the deployed app keeps receiving them and nothing about the source
changes.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}
