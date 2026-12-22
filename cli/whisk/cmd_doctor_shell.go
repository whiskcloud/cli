//purity:shell

package whisk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/whisk-run/cli/internal/output"

	"github.com/spf13/cobra"

	"io"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/contract/endpoints"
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
	b, bound, _ := config.LoadBinding(s.env.Dir)
	org, app := doctorTarget(b.Org, b.App, s.orgFlag, s.appFlag)
	client, _, err := s.client()
	if err != nil {
		return doctor.Options{Dir: s.env.Dir, Fix: fix}
	}
	platform := doctorAsksPlatform(bound, s.orgFlag, s.appFlag)
	return doctor.Options{
		Dir: s.env.Dir, Fix: fix, Org: org, App: app,
		OtherApps: func(ctx context.Context) ([]doctor.OtherApp, error) {
			orgs, err := packagesEverywhere(ctx, client)
			return otherApps(orgs), doctorPlatformErr(err)
		},
		Validate:       doctorValidate(platform, client, org, app),
		Packages:       doctorPackages(platform, client, org, app),
		CheckLockfiles: doctorLockfiles(platform, client, org, app),
		BoundGitURL:    doctorGitURL(bound, client, b.Org, b.App),
	}
}

func doctorValidate(asked bool, client *api.Client, org, app string) func(context.Context, []byte) (api.Validation, error) {
	if !asked {
		return nil
	}
	return func(ctx context.Context, m []byte) (api.Validation, error) {
		v, err := client.Validate(ctx, org, app, m)
		return v, doctorPlatformErr(err)
	}
}

func doctorPackages(asked bool, client *api.Client, org, app string) func(context.Context) (api.Packages, error) {
	if !asked {
		return nil
	}
	return func(ctx context.Context) (api.Packages, error) {
		p, err := api.Call(ctx, client, endpoints.GetPackages, org, app)
		return p, doctorPlatformErr(err)
	}
}

func doctorLockfiles(asked bool, client *api.Client, org, app string) func(context.Context, []api.Lockfile) (api.PackageCheck, error) {
	if !asked {
		return nil
	}
	return func(ctx context.Context, files []api.Lockfile) (api.PackageCheck, error) {
		c, err := client.CheckPackages(ctx, org, app, files)
		return c, doctorPlatformErr(err)
	}
}

func doctorGitURL(bound bool, client *api.Client, org, app string) func(context.Context) (string, error) {
	if !bound {
		return nil
	}
	return func(ctx context.Context) (string, error) {
		a, err := api.Call(ctx, client, endpoints.GetApp, org, app)
		return a.GitURL, doctorPlatformErr(err)
	}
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

func doctorPlatformErr(err error) error {
	var u *api.Unavailable
	if errors.As(err, &u) {
		if e := apiTLSUntrusted(u.Err, runtime.GOOS, os.Getenv); e != nil {
			return fmt.Errorf("%s: %s %s", e.Code, e.Message, e.Fix)
		}
	}
	return err
}

func printReport(p output.Printer, w io.Writer, rep doctor.Report) {
	_, _ = io.WriteString(w, reportText(p, rep))
}
