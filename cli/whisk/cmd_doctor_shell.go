//purity:shell

package whisk

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/contract/endpoints"
	"io"
)

func doctorCmd(s *session) *cobra.Command {
	c := doctorCommand(func(cmd *cobra.Command, args []string) error {
		fix, _ := cmd.Flags().GetBool("fix")
		return s.runDoctor(fix)
	})
	c.Flags().Bool("fix", false, "apply the safe fixes")
	return c
}

func (s *session) doctorOptions(fix bool) doctor.Options {
	opts := doctor.Options{Dir: s.env.Dir, Fix: fix}
	b, bound, _ := config.LoadBinding(s.env.Dir)
	org, app := doctorTarget(b.Org, b.App, s.orgFlag, s.appFlag)
	client, _, err := s.client()
	if err != nil {
		return opts
	}
	opts.Org, opts.App = org, app
	opts.OtherApps = func(ctx context.Context) ([]doctor.OtherApp, error) {
		orgs, err := packagesEverywhere(ctx, client)
		return otherApps(orgs), doctorPlatformErr(err)
	}
	platform := doctorAsksPlatform(bound, s.orgFlag, s.appFlag)
	if platform {
		opts.Validate = func(ctx context.Context, m []byte) (api.Validation, error) {
			v, err := client.Validate(ctx, org, app, m)
			return v, doctorPlatformErr(err)
		}
		opts.Packages = func(ctx context.Context) (api.Packages, error) {
			p, err := api.Call(ctx, client, endpoints.GetPackages, org, app)
			return p, doctorPlatformErr(err)
		}
		opts.CheckLockfiles = func(ctx context.Context, files []api.Lockfile) (api.PackageCheck, error) {
			c, err := client.CheckPackages(ctx, org, app, files)
			return c, doctorPlatformErr(err)
		}
	}
	if bound {
		opts.BoundGitURL = func(ctx context.Context) (string, error) {
			a, err := api.Call(ctx, client, endpoints.GetApp, b.Org, b.App)
			return a.GitURL, doctorPlatformErr(err)
		}
	}
	return opts
}

func (s *session) runDoctor(fix bool) error {
	rep, err := doctor.Run(s.ctx, s.doctorOptions(fix))
	if err != nil {
		return err
	}
	verdict := doctorOutcome(rep, s.printer.JSON)
	if verdict.Passed {
		s.printer.Result(verdict.Result, func(w io.Writer) { printReport(s.printer, w, rep) })
		return nil
	}
	if verdict.PrintReport {
		printReport(s.printer, s.env.Stdout, rep)
	}
	return verdict.Err
}
