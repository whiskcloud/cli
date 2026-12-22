package whisk

import (
	"fmt"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
)

func pushDeviceRows(items []apitypes.PushDevice, loc *time.Location) [][]string {
	return lo.Map(items, func(d apitypes.PushDevice, _ int) []string {
		return []string{d.User, d.Label, d.Service, d.CreatedAt.In(loc).Format(time.DateTime), deliveredAt(d.LastOKAt, "never", loc)}
	})
}

func deliveredAt(t *time.Time, never string, loc *time.Location) string {
	if t == nil {
		return never
	}
	return t.In(loc).Format(time.DateTime)
}

func recipients(to []string) []any {
	return lo.Map(to, func(u string, _ int) any { return u })
}

func sentText(sent apitypes.PushSent) string {
	if sent.Devices == 0 {
		return fmt.Sprintf("%s: nobody named has a device with notifications on.\n", sent.ID)
	}
	return fmt.Sprintf("%s: going to %d devices. whisk push status %s says what became of it.\n", sent.ID, sent.Devices, sent.ID)
}

func deliveryRows(deliveries []apitypes.PushDelivery, loc *time.Location) [][]string {
	return lo.Map(deliveries, func(d apitypes.PushDelivery, _ int) []string {
		return []string{d.User, d.Device, d.Status, fmt.Sprint(d.Attempts), deliveredAt(d.At, "", loc), d.Detail}
	})
}

func pushCommand() *cobra.Command {
	return &cobra.Command{Use: "push", Short: "The push notifications the app sends"}
}

func pushDevicesCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "devices",
		Short: "The devices people turned the app's notifications on for",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func pushSendCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "send --to <user> --title <title>",
		Short: "Send a notification to people's devices, to try it",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}
