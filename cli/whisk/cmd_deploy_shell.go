//purity:shell

package whisk

import (
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	werrors "github.com/whisk-run/contract/errors"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
)

func deployCmd(s *session) *cobra.Command {
	c := deployCommand(func(cmd *cobra.Command, _ []string) error {
		opts := deployOptionsOf(cmd.Flags())
		if err := messageRefused(opts.Message); err != nil {
			return err
		}
		return deployRunner(opts)(s, opts)
	})
	c.Flags().String("env", "", "production or preview (default: production from main or master, preview from any other branch)")
	c.Flags().String("branch", "", "the local branch to push (default: the current one)")
	c.Flags().Bool("no-wait", false, "print the deploy id and exit once the push is accepted")
	c.Flags().Bool("force", false, "skip doctor")
	c.Flags().Bool("commit", false, "commit everything not ignored as \"whisk deploy\" before pushing (default true when the directory is not a repository yet)")
	c.Flags().StringArrayP("message", "m", nil, "what changed, shown with the deploy: the first -m is the title (at most 72 characters), each further -m one thing people will see (at most 160); commits uncommitted changes with it (implies --commit)")
	c.Flags().String("build", "", "deploy this build as it is, with no push (a security fix Whisk built)")
	return c
}

func deployOptionsOf(flags *pflag.FlagSet) deployOptions {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	on := func(name string) bool { v, _ := flags.GetBool(name); return v }
	lines, _ := flags.GetStringArray("message")
	return deployOptions{Env: text("env"), Branch: text("branch"), NoWait: on("no-wait"), Force: on("force"), Commit: on("commit"), CommitSet: flags.Changed("commit"), Message: strings.Join(lines, "\n\n"), Build: text("build")}
}

func (s *session) checkBoundRemote(org, app, gitURL string) error {
	flagsGiven := s.orgFlag != "" || s.appFlag != ""
	if flagsGiven {
		return nil
	}
	cur, err := s.gitRun(nil, "remote", "get-url", "whisk")
	if err != nil {
		return err
	}
	if verdict := bindingVerdict(flagsGiven, cur.Out(), gitcmd.Redact(cur.Out()), cur.OK(), gitURL, org+"/"+app); verdict != nil {
		return verdict
	}
	return nil
}

func (s *session) deployErrorOf(client *api.Client, org, app, id string) *werrors.Detail {
	d, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, id)
	if err != nil {
		return nil
	}
	return d.Error
}

func (s *session) grantsIfNeeded(needed bool, client *api.Client, org, app, id string) []api.GrantNeeded {
	if !needed {
		return nil
	}
	d, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, id)
	if err != nil {
		s.printer.Progress("Could not read what the deploy waits on: %v", err)
		return nil
	}
	return d.GrantsNeeded
}

func (s *session) appUnsetIfNeeded(needed bool, client *api.Client, org, app string) []string {
	if !needed {
		return nil
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		s.printer.Progress("Could not list the unset secrets: %v", err)
		return nil
	}
	return a.UnsetSecrets
}

func (s *session) rehearsalIfNeeded(needed bool, client *api.Client, org, app, id string) *apitypes.Rehearsal {
	if !needed {
		return nil
	}
	d, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, id)
	if err != nil {
		s.printer.Progress("Could not read the deploy's rehearsal: %v", err)
		return nil
	}
	return d.Rehearsal
}

func (s *session) deployBlocked(client *api.Client, org, app string, ev api.DeployEvent) error {
	detail := s.errorOrFetched(ev, client, org, app)
	if promoted := promotionBlock(ev.DeployID, detail); promoted != nil {
		return promoted
	}
	fromError, unset := blockedSets(ev)
	fetched := s.grantsIfNeeded(needsGrantFetch(fromError), client, org, app, ev.DeployID)
	grants := mergedGrants(fromError, fetched)
	appUnset := s.appUnsetIfNeeded(needsAppUnset(grants, unset), client, org, app)
	rehearsal := s.rehearsalIfNeeded(hasDataGrant(grants), client, org, app, ev.DeployID)
	return deployBlockVerdict(ev, fetched, appUnset, rehearsal, s.dashboard(), org, app, time.Local)
}

func (s *session) errorOrFetched(ev api.DeployEvent, client *api.Client, org, app string) *werrors.Detail {
	known := ev.Error != nil
	if known {
		return ev.Error
	}
	return s.deployErrorOf(client, org, app, ev.DeployID)
}
