package whisk

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/webhook"
)

type presetRow struct {
	Name      string `json:"name"`
	Header    string `json:"header"`
	Algorithm string `json:"algorithm"`
	Encoding  string `json:"encoding"`
	Payload   string `json:"payload"`
	Tolerance int    `json:"tolerance_seconds"`
}

func webhooksCommand() *cobra.Command {
	return &cobra.Command{Use: "webhooks", Short: "Webhook sources the app receives"}
}

func webhooksListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the app's sources with the URL to paste into each provider",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func webhooksAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <name>",
		Short: "Write a webhook source into whisk.yaml",
		Long: `Adds the source to the manifest. A source names a route the app must answer, so it
belongs to the app's code: the platform declares it at the next push, and the URL to paste into
the provider appears in whisk webhooks list once that push has landed.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func webhooksEventsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "events [source]",
		Short: "What a source received, newest first; the source may be left out when the app has one",
		Args:  cobra.MaximumNArgs(1),
		RunE:  run,
	}
}

func onlySource(sources []api.Source) (string, error) {
	names := lo.Map(sources, func(w api.Source, _ int) string { return w.Name })
	switch len(names) {
	case 0:
		return "", &output.Error{Code: "NOT_FOUND", Message: "The app has no webhook sources, so nothing has been received.",
			Fix: "Add one with whisk webhooks add <name>, then deploy.", Exit: output.ExitError}
	case 1:
		return names[0], nil
	}
	return "", &output.Error{Code: "INVALID_REQUEST", Message: "The app has more than one webhook source: " + strings.Join(names, ", ") + ".",
		Fix: "Name one, as in whisk webhooks events " + names[0] + ".", Exit: output.ExitValidation}
}

func webhooksReplayCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "replay <source> <event-id>",
		Short: "Send a stored delivery to the app again",
		Args:  cobra.ExactArgs(2),
		RunE:  run,
	}
}

func webhooksPresetsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "presets",
		Short: "List the signature presets the platform verifies",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func presetRows(all map[string]webhook.Preset) []presetRow {
	return lo.Map(slices.Sorted(maps.Keys(all)), func(n string, _ int) presetRow {
		p := all[n]
		return presetRow{Name: n, Header: p.Header, Algorithm: p.Algorithm, Encoding: p.Encoding, Payload: p.Payload, Tolerance: p.ToleranceSeconds}
	})
}

func presetTable(rows []presetRow) []reportBlock {
	return []reportBlock{{Header: []string{"PRESET", "SIGNATURE HEADER", "ALGORITHM", "TOLERANCE"}, Rows: lo.Map(rows, func(r presetRow, _ int) []string {
		header, algorithm := presetSigning(r)
		return []string{r.Name, header, algorithm, presetTolerance(r.Tolerance)}
	})}}
}

func presetSigning(r presetRow) (header, algorithm string) {
	switch r.Name {
	case webhook.PresetToken:
		return "-", "secret in the URL"
	case webhook.PresetHMAC:
		return "-", "hmac, settings in the manifest"
	}
	return r.Header, r.Algorithm
}

func presetTolerance(seconds int) string {
	if seconds > 0 {
		return fmt.Sprintf("%ds", seconds)
	}
	return "-"
}

func webhookListBlocks(sources []api.Source) []reportBlock {
	if len(sources) == 0 {
		return []reportBlock{{Text: "This app receives no webhooks. Declare one under webhooks: in whisk.yaml, or run whisk webhooks add."}}
	}
	return []reportBlock{{Header: []string{"SOURCE", "PRESET", "URL", "SECRET", "LAST 100"}, Rows: lo.Map(sources, func(src api.Source, _ int) []string {
		return []string{src.Name, src.Preset, src.URL, secretText(src), deliveryText(src)}
	})}}
}

func webhookEventBlocks(source string, list []api.WebhookEvent, loc *time.Location) []reportBlock {
	if len(list) == 0 {
		return []reportBlock{{Text: "Nothing has arrived at " + source + " yet."}}
	}
	return []reportBlock{{Header: []string{"EVENT", "RECEIVED", "VERIFIED", "DELIVERY", "TRIES", "WHY"}, Rows: lo.Map(list, func(e api.WebhookEvent, _ int) []string {
		return []string{e.ID, e.ReceivedAt.In(loc).Format(time.RFC3339), verifiedText(e), string(e.Status), fmt.Sprint(e.Attempts), deliveryWhy(e)}
	})}}
}

func webhookHandler(name, preset, secret, handler string) (string, error) {
	if preset == "" {
		return "", output.New("INVALID_REQUEST", "A source needs a preset.", "Pass --preset stripe, or run whisk webhooks presets to see them all.", nil)
	}
	if _, known := webhook.Presets()[preset]; !known && preset != webhook.PresetHMAC && preset != webhook.PresetToken {
		return "", output.New("INVALID_REQUEST", preset+" is not a webhook preset.", "Run whisk webhooks presets to see them all.", map[string]any{"preset": preset})
	}
	if secret == "" && preset != webhook.PresetToken {
		return "", output.New("INVALID_REQUEST", "A signed source needs the name of its signing secret.",
			"Pass --secret STRIPE_WEBHOOK_SECRET; declare it under secrets: too, and a person sets its value in the dashboard.", nil)
	}
	return lo.CoalesceOrEmpty(handler, "/hooks/"+name), nil
}

func webhookTaken(m manifest.Manifest, name string) error {
	if _, exists := m.WebhookByName(name); exists {
		return output.New("INVALID_REQUEST", "whisk.yaml already declares a source called "+name+".",
			"Edit the entry in whisk.yaml, or choose another name.", map[string]any{"source": name})
	}
	return nil
}

func webhookAddedBlocks(name, handler, secret string, updated bool) []reportBlock {
	return slices.Concat(
		[]reportBlock{{Text: fmt.Sprintf("Added %s to whisk.yaml, handled at %s.", name, handler)}},
		lo.Ternary(updated, []reportBlock{{Text: fmt.Sprintf("Added %s to secrets: as well; a person sets its value in the dashboard.", secret)}}, nil),
		[]reportBlock{{Text: fmt.Sprintf("Write the %s route, then push. whisk webhooks list then prints the URL to paste into the provider.", handler)}},
	)
}

func addToSecrets(text, secret string) string {
	lines := strings.Split(text, "\n")
	i := slices.IndexFunc(lines, listsSecrets)
	if i < 0 {
		return text + "\n\nsecrets: [" + secret + "]"
	}
	rest := secretsValue(lines[i])
	if rest == "" {
		return strings.Join(slices.Concat(lines[:i+1], []string{"  - " + secret}, lines[i+1:]), "\n")
	}
	inner := strings.TrimSpace(rest[1 : len(rest)-1])
	listed := lo.Ternary(inner == "", secret, inner+", "+secret)
	return strings.Join(slices.Concat(lines[:i], []string{"secrets: [" + listed + "]"}, lines[i+1:]), "\n")
}

func secretsValue(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "secrets:"))
}

func listsSecrets(line string) bool {
	if !strings.HasPrefix(strings.TrimSpace(line), "secrets:") {
		return false
	}
	rest := secretsValue(line)
	return rest == "" || strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]")
}

func blockIndex(text, key string) int {
	return slices.IndexFunc(strings.Split(text, "\n"), func(line string) bool { return strings.HasPrefix(line, key) })
}

func insertAfterBlock(text string, idx int, entry string) string {
	lines := strings.Split(text, "\n")
	end := blockEnd(lines, idx)
	return strings.Join(slices.Concat(lines[:end], strings.Split(strings.TrimRight(entry, "\n"), "\n"), lines[end:]), "\n")
}

func blockEnd(lines []string, idx int) int {
	after := lines[idx+1:]
	next := slices.IndexFunc(after, func(line string) bool {
		return line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t")
	})
	body := after[:lo.Ternary(next < 0, len(after), next)]
	for i, line := range slices.Backward(body) {
		if strings.TrimSpace(line) != "" {
			return idx + 1 + i + 1
		}
	}
	return idx + 1
}

func namesInclude(list []string, want string) bool {
	return slices.Contains(list, want)
}

func secretText(src api.Source) string {
	switch {
	case src.Preset == webhook.PresetToken:
		return "token in the URL"
	case src.Secret == "":
		return "none declared"
	case !src.SecretSet:
		return src.Secret + " (unset)"
	default:
		return src.Secret
	}
}

func deliveryText(src api.Source) string {
	if src.Events == 0 {
		return "nothing yet"
	}
	if src.Unverified == 0 {
		return fmt.Sprintf("%d received, all verified", src.Events)
	}
	return fmt.Sprintf("%d received, %.0f%% unverified", src.Events, src.Unverified*100)
}

func verifiedText(e api.WebhookEvent) string {
	if e.Verified {
		return "yes"
	}
	if e.Reason != "" {
		return "no (" + e.Reason + ")"
	}
	return "no"
}

func deliveryWhy(e api.WebhookEvent) string {
	if e.LastError == nil {
		return ""
	}
	why := strings.Join(strings.Fields(e.LastError.Error), " ")
	if e.LastError.Status > 0 {
		return clipWhy(strings.TrimSpace(fmt.Sprintf("HTTP %d %s", e.LastError.Status, why)))
	}
	return clipWhy(why)
}

func clipWhy(why string) string {
	if r := []rune(why); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return why
}

func webhookEntry(name, preset, secret, handler string) string {
	secretLine := lo.Ternary(secret != "", fmt.Sprintf("    secret: %s\n", secret), "")
	return fmt.Sprintf("  - name: %s\n    preset: %s\n", name, preset) + secretLine + fmt.Sprintf("    handler: %s\n", handler)
}

func withWebhookEntry(text, entry string) string {
	if idx := blockIndex(text, "webhooks:"); idx >= 0 {
		return insertAfterBlock(text, idx, entry)
	}
	return text + "\n\nwebhooks:\n" + entry
}

func addWebhookEntryText(parse func([]byte) (manifest.Manifest, error), raw, name, preset, secret, handler string) (string, bool, error) {
	text := strings.TrimRight(raw, "\n")
	current, err := parse([]byte(text))
	if err != nil {
		return "", false, output.New("MANIFEST_INVALID", "whisk.yaml does not parse, so it cannot be edited.", "Run whisk doctor to see what is wrong.", nil)
	}
	addSecret := secret != "" && !namesInclude(current.Secrets, secret)
	edited := strings.TrimRight(withWebhookEntry(declaring(text, secret, addSecret), webhookEntry(name, preset, secret, handler)), "\n") + "\n"
	if _, err := parse([]byte(edited)); err != nil {
		return "", false, output.New("MANIFEST_INVALID", "The edit would leave whisk.yaml invalid, so nothing was written.",
			"Add the source by hand under webhooks: in whisk.yaml.", map[string]any{"error": err.Error()})
	}
	return edited, addSecret, nil
}

func declaring(text, secret string, add bool) string {
	if add {
		return addToSecrets(text, secret)
	}
	return text
}

func manifestMissing(path string) *output.Error {
	return output.New("MANIFEST_INVALID", "whisk.yaml was not found at "+path+".", "Run the command from the app directory.", nil)
}
