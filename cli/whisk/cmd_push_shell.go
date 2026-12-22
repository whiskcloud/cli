//purity:shell

package whisk

import (
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func pushCmd(s *session) *cobra.Command {
	push := pushCommand()
	push.AddCommand(pushDevicesCmd(s), pushSendCmd(s), pushStatusCmd(s))
	return push
}

func pushDevicesCmd(s *session) *cobra.Command {
	devices := pushDevicesCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		user, _ := cmd.Flags().GetString("user")
		list, err := api.Send(s.ctx, client, endpoints.ListPushDevices, apitypes.PushDeviceQuery{User: user}, org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "devices": list.Items}, func(w io.Writer) {
			s.printPushDevices(w, list.Items)
		})
		return nil
	})
	devices.Flags().String("user", "", "only this person's devices, by the app's key for them")
	return devices
}

func (s *session) printPushDevices(w io.Writer, items []apitypes.PushDevice) {
	none := len(items) == 0
	if none {
		_, _ = io.WriteString(w, "No devices.\n")
		return
	}
	s.printer.Table(w, []string{"USER", "DEVICE", "SERVICE", "ADDED", "LAST DELIVERED"}, pushDeviceRows(items, time.Local))
}

func pushRequestOf(flags *pflag.FlagSet) apitypes.SendPushRequest {
	to, _ := flags.GetStringSlice("to")
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	return apitypes.SendPushRequest{To: recipients(to), Title: text("title"), Body: text("body"), URL: text("url"), FallbackEmail: text("fallback-email")}
}

func pushSendCmd(s *session) *cobra.Command {
	send := pushSendCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		sent, err := api.Send(s.ctx, client, endpoints.SendPush, pushRequestOf(cmd.Flags()), org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "send": sent}, func(w io.Writer) {
			_, _ = io.WriteString(w, sentText(sent))
		})
		return nil
	})
	send.Flags().StringSlice("to", nil, "the person, by the app's key for them; repeat for more")
	send.Flags().String("title", "", "the notification's title")
	send.Flags().String("body", "", "its text")
	send.Flags().String("url", "", "the page a tap opens, a path such as /tickets/42")
	send.Flags().String("fallback-email", "", "an address to email when no device takes it")
	_ = send.MarkFlagRequired("to")
	_ = send.MarkFlagRequired("title")
	return send
}

func pushStatusCmd(s *session) *cobra.Command {
	status := &cobra.Command{
		Use:   "status <id>",
		Short: "What became of a notification: each device's copy delivered, retrying, gone, refused or expired",
		Long: `Reads what became of a notification by the id POST .../push/send answered, for the bound app:
each device's copy, how many times it was tried and the push service's answer. gone means the
device's subscription expired or was withdrawn, and Whisk forgot it. A send is kept 7 days.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			got, err := api.Call(s.ctx, client, endpoints.GetPushSend, org, app, args[0])
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "send": got}, func(w io.Writer) { printPushSend(s.printer, w, got) })
			return nil
		},
	}
	return status
}

func printPushSend(p output.Printer, w io.Writer, send apitypes.PushSend) {
	_, _ = io.WriteString(w, send.ID+" "+send.Status+"\n")
	quiet := len(send.Deliveries) == 0
	if quiet {
		return
	}
	_, _ = io.WriteString(w, "\n")
	p.Table(w, []string{"USER", "DEVICE", "STATUS", "TRIES", "AT", "DETAIL"}, deliveryRows(send.Deliveries, time.Local))
}
