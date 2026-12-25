//purity:shell

package whisk

import (
	"context"
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func scanFlagsOf(fs *pflag.FlagSet) scanFlags {
	on := func(name string) bool { v, _ := fs.GetBool(name); return v }
	return scanFlags{now: on("now"), all: on("all"), fix: on("fix")}
}

func withScanFlags(c *cobra.Command) *cobra.Command {
	c.Flags().Bool("now", false, "check the live build again now and wait for the result")
	c.Flags().Bool("fix", false, "move each serious finding in the app's own lockfiles to the version that fixes it, here, for you to commit and deploy")
	c.Flags().Bool("all", false, "list the packages to upgrade in every app you can deploy, in every business")
	return c
}

func scanCmd(s *session) *cobra.Command {
	return withScanFlags(&cobra.Command{
		Use:   "scan",
		Short: "Known vulnerabilities in the live app's packages and the versions that fix them",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return s.scan(scanFlagsOf(cmd.Flags())) },
	})
}

func (s *session) scan(f scanFlags) error {
	if bad := scanFlagsRefusal(f); bad != nil {
		return bad
	}
	if f.all {
		return scanAll(s)
	}
	return s.scanOne(f)
}

func (s *session) scanOne(f scanFlags) error {
	org, app, err := s.target()
	if err != nil {
		return err
	}
	client, _, err := s.client()
	if err != nil {
		return wrap(err)
	}
	p, err := s.scannedPackages(client, org, app, f.now)
	if err != nil {
		return err
	}
	if f.fix {
		return scanFixApp(s, org, app, p)
	}
	views := renderPackages(localZone(), app, p)
	s.printer.Result(scanResult(org, app, p), func(w io.Writer) {
		for _, v := range views {
			s.printTabled(w, v)
		}
	})
	return nil
}

func (s *session) scannedPackages(client *api.Client, org, app string, now bool) (api.Packages, error) {
	if now {
		if err := s.scanNow(client, org, app); err != nil {
			return api.Packages{}, err
		}
	}
	p, err := api.Call(s.ctx, client, endpoints.GetPackages, org, app)
	return p, wrap(err)
}

func (s *session) scanNow(client *api.Client, org, app string) error {
	queued, err := api.Call(s.ctx, client, endpoints.ScanPackages, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Progress("scan: checking %s's packages (%s)", app, queued.ID)
	done, err := followScan(s.ctx, client, org, app, queued.ID, scanEvery, 10*time.Minute)
	if err != nil {
		return wrap(err)
	}
	bad := scanOutcome(done)
	if bad != nil {
		return bad
	}
	return nil
}

func followScan(ctx context.Context, client *api.Client, org, app, id string, every, limit time.Duration) (api.PackageScan, error) {
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return pollScan(limited, client, org, app, id, every)
}

func pollScan(ctx context.Context, client *api.Client, org, app, id string, every time.Duration) (api.PackageScan, error) {
	p, err := api.Call(ctx, client, endpoints.GetPackageScan, org, app, id)
	if err != nil {
		return p, err
	}
	finished := scanTerminal(p.Status)
	if finished {
		return p, nil
	}
	select {
	case <-ctx.Done():
		return p, scanTimeout(id, p.Status)
	case <-time.After(every):
		return pollScan(ctx, client, org, app, id, every)
	}
}

func scanAll(s *session) error {
	client, _, err := s.client()
	if err != nil {
		return wrap(err)
	}
	orgs, err := packagesEverywhere(s.ctx, client)
	none := nothingAsked(orgs, err)
	if none {
		return wrap(err)
	}
	if err != nil {
		s.printer.Progress("scan: some businesses could not be asked: %v", err)
	}
	view := scanAllView(orgs)
	result := map[string]any{"apps": view.Apps, "clean": view.Clean, "not_included": view.NotIncluded}
	s.printer.Result(result, func(w io.Writer) { printScanAll(s.printer, w, view, time.Local) })
	return nil
}

func scanFixApp(s *session, org, app string, p api.Packages) error {
	if refused := scanFixRefusal(app, p); refused != nil {
		return refused
	}
	steps, skipped := planScanFix(p.Scan.Findings)
	r, err := scanFix(s.ctx, s.env.Dir, steps, skipped, s.printer.Progress)
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "scan": p.Scan.ID, "fix": r}, func(w io.Writer) { printScanFix(w, r) })
	return nil
}
