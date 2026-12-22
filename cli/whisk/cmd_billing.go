package whisk

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/status"
)

func billingCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:     "billing",
		Aliases: []string{"usage"},
		Short:   "The org's plan, this month's usage against it, and the next invoice",
		Long: `Shows the org's plan, what it has used this month against each allowance, the overage so far,
the next invoice, and whether a payment has failed and when the apps would stop. Changing the
plan is done from the dashboard's billing page, because a card may be needed. Owners and
billing contacts.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func billingResult(org string, b api.Billing) map[string]any {
	raw, _ := json.Marshal(b)
	return lo.Assign(jsonFields(raw), map[string]any{"org": org})
}

func jsonFields(raw []byte) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func planLine(b api.Billing) string {
	price, per := planPrice(b)
	if price == 0 {
		return fmt.Sprintf("Plan: %s. Usage for %s:", b.Plan.Name, b.Period)
	}
	return fmt.Sprintf("Plan: %s, $%d a %s. Usage for %s:", b.Plan.Name, price, per, b.Period)
}

func planPrice(b api.Billing) (int, string) {
	if b.Interval == "year" {
		return b.Plan.AnnualUSD, "year"
	}
	return b.Plan.MonthlyUSD, "month"
}

type allowance struct{ label, usage, limit string }

func usageRows(b api.Billing) [][]string {
	return lo.Map([]allowance{
		{"members", "members", "members"},
		{"apps", "apps", "apps"},
		{"storage", "storage_bytes", "storage_bytes"},
		{"runs this month", "runs", "runs_per_month"},
		{"emails today", "emails_today", "emails_per_day"},
	}, func(r allowance, _ int) []string {
		limit := b.Limits[r.limit]
		included := "none"
		if limit > 0 {
			return []string{r.label, allowanceAmount(r.usage, b.Usage[r.usage]), allowanceAmount(r.usage, limit)}
		}
		return []string{r.label, allowanceAmount(r.usage, b.Usage[r.usage]), included}
	})
}

func allowanceAmount(usage string, n int64) string {
	if usage == "storage_bytes" {
		return billingSize(n)
	}
	return fmt.Sprintf("%d", n)
}

func noteIf(on bool, note func() string) []string {
	if !on {
		return nil
	}
	return []string{note()}
}

func billingNotes(b api.Billing) []string {
	invoiced := b.NextInvoice != nil && b.NextInvoice.At != nil
	trial := b.Trial
	return slices.Concat(
		noteIf(b.Canary, func() string { return "This is the platform's canary org, which is never billed." }),
		noteIf(b.OverageCents > 0, func() string { return fmt.Sprintf("Overage so far this month: %s.", money(b.OverageCents, "usd")) }),
		noteIf(invoiced, func() string {
			return fmt.Sprintf("Next invoice: %s on %s.", money(b.NextInvoice.AmountCents, b.NextInvoice.Currency), b.NextInvoice.At.Format("2 Jan 2006"))
		}),
		timelineNotes(b),
		noteIf(trial.Active && trial.EndsAt != nil, func() string {
			return fmt.Sprintf("Free trial of %s: it ends on %s, and Stripe then charges the card. End it before then from the dashboard's billing page and nothing is charged.", b.Plan.Name, trial.EndsAt.Format("2 Jan 2006"))
		}),
		noteIf(!b.Payments, func() string { return "Payments are not configured on this platform; usage is still measured." }),
	)
}

func timelineNotes(b api.Billing) []string {
	t := b.Timeline
	switch {
	case t.StopsAt != nil:
		return []string{fmt.Sprintf("A payment failed. Update the card from the dashboard before %s, or the apps stop then.", t.StopsAt.Format("2 Jan 2006"))}
	case t.Status == status.OrgFrozen && t.FrozenReason == "payment" && t.ShreddingAt != nil:
		return []string{fmt.Sprintf("The apps are paused for an unpaid invoice. Paying it brings them back; the data is kept until %s.", t.ShreddingAt.Format("2 Jan 2006"))}
	case t.Status == status.OrgShredding && t.ShreddedAt != nil:
		return []string{fmt.Sprintf("The org is being deleted on %s. Run whisk export --wait before then to keep a copy.", t.ShreddedAt.Format("2 Jan 2006"))}
	}
	return nil
}

func billingBlocks(b api.Billing) []reportBlock {
	return slices.Concat(
		[]reportBlock{{Text: planLine(b)}, {Header: []string{"ALLOWANCE", "USED", "INCLUDED"}, Rows: usageRows(b)}},
		lo.Map(billingNotes(b), func(line string, _ int) reportBlock { return reportBlock{Text: line} }),
	)
}

func money(cents int64, currency string) string {
	return fmt.Sprintf("%s %.2f", strings.ToUpper(lo.CoalesceOrEmpty(currency, "usd")), float64(cents)/100)
}

func billingSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
