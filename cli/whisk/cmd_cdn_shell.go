//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"

	"github.com/whisk-run/cli/internal/api"
)

func (s *session) cdnStatus(*cobra.Command, []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	c, err := api.Call(s.ctx, client, endpoints.AppCDN, org, app)
	if err != nil {
		return wrap(err)
	}
	address := cdnAddress(s, client, org, app, c)
	s.printer.Result(map[string]any{"org": org, "app": app, "cdn": c}, func(w io.Writer) { s.printBlocks(w, cdnBlocks(app, c, address, time.Local)) })
	return nil
}

func (s *session) cdnSet(on bool) func(*cobra.Command, []string) error {
	return func(*cobra.Command, []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		c, err := api.Send(s.ctx, client, endpoints.SetAppCDN, apitypes.AppCDNRequest{On: on}, org, app)
		if err != nil {
			return wrap(err)
		}
		address := cdnAddress(s, client, org, app, c)
		s.printer.Result(map[string]any{"org": org, "app": app, "cdn": c}, func(w io.Writer) {
			fmt.Fprintln(w, cdnTurningText(on, app))
			s.printBlocks(w, cdnBlocks(app, c, address, time.Local))
		})
		return nil
	}
}

func cdnAddress(s *session, client *api.Client, org, app string, c api.CDN) string {
	needed := cdnBareText(c.Hostnames, "") != ""
	if !needed {
		return ""
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return ""
	}
	return a.Hostname
}

func cdnCmd(s *session) *cobra.Command {
	cdn := cdnCommand(s.cdnStatus)
	cdn.AddCommand(
		cdnSubcommand("status", "Whether the CDN is on, each hostname's route, and this month's traffic", s.cdnStatus),
		cdnSubcommand("on", "Serve the app through the CDN", s.cdnSet(true)),
		cdnSubcommand("off", "Serve the app from Whisk's servers again", s.cdnSet(false)),
		cdnPurgeCmd(s))
	return cdn
}
