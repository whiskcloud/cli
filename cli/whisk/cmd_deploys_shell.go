//purity:shell

package whisk

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func deploysCmd(s *session) *cobra.Command {
	list := deploysListCmd(s)
	deploys := deploysCommand(list.RunE)
	deploys.Flags().AddFlagSet(list.Flags())
	deploys.AddCommand(list, deployInfoCmd(s), deployCancelCmd(s), deployLogCmd(s), deploysRebuildCmd(s))
	return deploys
}

func deployInfoCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "info <id>",
		Short: "Show one deploy with its phases",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			d, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, args[0])
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "deploy": d}, func(w io.Writer) { printDeploy(s.printer, w, d) })
			return nil
		},
	}
}

func printDeploy(p output.Printer, w io.Writer, d api.Deploy) {
	_, _ = io.WriteString(w, renderDeploy(localZone(), p, d))
}

func deployCancelCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <id>",
		Short: "Cancel a deploy that has not finished",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			d, err := api.Call(s.ctx, client, endpoints.CancelDeploy, org, app, args[0])
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "deploy": d}, func(w io.Writer) {
				_, _ = io.WriteString(w, "Deploy "+d.ID+" is "+string(d.Status)+".\n")
			})
			return nil
		},
	}
}

func deployLogCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "log [<id>]",
		Short: "Print a deploy's whole build log, or the app's last lines when it failed to start",
		Long: `Prints the build log of the deploy's build, in full: the app's latest deploy when no id is
given. For a deploy whose app failed to start (HEALTH_CHECK_FAILED, CONTAINER_CRASHED) or to
migrate, it also prints the lines the deploy's error carries. --json gives {"deploy_id",
"build_id", "build_log", "app_log"}.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			d, err := deployToLog(s.ctx, client, org, app, args)
			if err != nil {
				return err
			}
			appLog := appLogLines(d.Error)
			if !s.json {
				return s.streamDeployLog(client, org, app, d.BuildID, appLog)
			}
			buildLog, err := s.wholeBuildLog(client, org, app, d.BuildID)
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"deploy_id": d.ID, "build_id": d.BuildID, "build_log": buildLog, "app_log": appLog}, nil)
			return nil
		},
	}
}

func (s *session) streamDeployLog(client *api.Client, org, app, buildID string, appLog []string) error {
	out := &logTail{w: s.printer.Out}
	if err := s.streamBuildLog(client, org, app, buildID, out); err != nil {
		return err
	}
	out.finish()
	_, _ = io.WriteString(s.printer.Out, appLogBlock(appLog))
	return nil
}

func (s *session) streamBuildLog(client *api.Client, org, app, buildID string, out io.Writer) error {
	if buildID == "" {
		return nil
	}
	return buildLogError(client.StreamBuildLog(s.ctx, org, app, buildID, out))
}

func (s *session) wholeBuildLog(client *api.Client, org, app, buildID string) (string, error) {
	if buildID == "" {
		return "", nil
	}
	text, err := client.BuildLog(s.ctx, org, app, buildID)
	return text, buildLogError(err)
}

func buildLogError(err error) error {
	if api.IsCode(err, "NOT_FOUND") {
		return nil
	}
	return wrap(err)
}

type logTail struct {
	w       io.Writer
	printed bool
	open    bool
}

func (t *logTail) Write(p []byte) (int, error) {
	blank := blankStart(t.printed, p)
	if blank {
		return len(p), nil
	}
	t.printed = true
	t.open = p[len(p)-1] != '\n'
	return t.w.Write(p)
}

func (t *logTail) finish() {
	_, _ = io.WriteString(t.w, logEnd(t.printed, t.open))
}

func deployToLog(ctx context.Context, client *api.Client, org, app string, args []string) (api.Deploy, error) {
	id, err := askedDeployID(ctx, client, org, app, args)
	if err != nil {
		return api.Deploy{}, err
	}
	d, err := api.Call(ctx, client, endpoints.GetDeploy, org, app, id)
	return d, wrap(err)
}

func askedDeployID(ctx context.Context, client *api.Client, org, app string, args []string) (string, error) {
	for _, id := range args {
		return id, nil
	}
	recent, err := client.ListDeploys(ctx, org, app, 1)
	if err != nil {
		return "", wrap(err)
	}
	return latestDeployID(recent)
}

func deploysListCmd(s *session) *cobra.Command {
	list := deploysListCommand(func(cmd *cobra.Command, args []string) error {
		if err := deployStatusError(flagText(cmd, "status")); err != nil {
			return err
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		limit, _ := cmd.Flags().GetInt("limit")
		envName, _ := cmd.Flags().GetString("env")
		wanted := flagText(cmd, "status")
		listed, err := client.ListEnvDeploys(s.ctx, org, app, envName, deploysAsked(wanted, limit))
		if err != nil {
			return wrap(err)
		}
		all := deploysIn(listed, wanted, limit)
		s.printer.Result(map[string]any{"org": org, "app": app, "deploys": all}, func(w io.Writer) {
			s.printDeploys(w, all, noDeploysIn(wanted, envName))
		})
		return nil
	})
	list.Flags().Int("limit", 20, "how many to show")
	list.Flags().String("env", "", "only this environment's deploys: production or preview:<branch> (default all)")
	list.Flags().String("status", "", "only deploys in this status, such as failed or live, among the newest 200 (default all)")
	return list
}

func (s *session) printDeploys(w io.Writer, all []api.Deploy, nothing string) {
	none := len(all) == 0
	if none {
		_, _ = io.WriteString(w, nothing)
		return
	}
	s.printer.Table(w, []string{"DEPLOY", "STATUS", "ENV", "COMMIT", "BRANCH", "CHANGE", "BY", "WHEN", "WHY"}, deployRows(localZone(), all))
}

func deploysRebuildCmd(s *session) *cobra.Command {
	rebuild := deploysRebuildCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		rebuildEnv, _ := cmd.Flags().GetString("env")
		d, err := api.Send(s.ctx, client, endpoints.CreateDeploy, api.CreateDeployRequest{Environment: rebuildEnv, Rebuild: true}, org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "deploy": d}, func(w io.Writer) {
			_, _ = io.WriteString(w, "Building "+short(d.CommitSHA)+" again as deploy "+d.ID+". Follow it with: whisk deploys info "+d.ID+"\n")
		})
		return nil
	})
	rebuild.Flags().String("env", "", "production or preview:<branch> (default production)")
	return rebuild
}
