//purity:shell

package whisk

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/cli/scaffold"
	"github.com/whisk-run/cli/templates"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/run/runhttp"
)

func writeExampleGraph(dir string, fn manifest.Function) error {
	return safefile.Write(dir, fn.Graph, []byte(exampleGraph(fn.Name)), 0o644)
}

func createApp(s *session, slug string) (createdApp, error) {
	client, _, err := s.client()
	if err != nil {
		return createdApp{}, err
	}
	org, err := s.org()
	if err != nil {
		return createdApp{}, err
	}
	app, err := api.Send(s.ctx, client, endpoints.CreateApp, api.CreateAppRequest{Slug: slug, Name: slug}, org)
	if err != nil {
		return createdApp{}, wrap(err)
	}
	return createdApp{App: app, OrgSlug: org}, nil
}

func (s *session) writeTemplate(dir, name, slug string) ([]string, error) {
	repo, remote := templates.Remote[templates.Names[name]]
	if !remote {
		return templates.Write(dir, name, slug)
	}
	base := lo.CoalesceOrEmpty(s.env.Getenv("WHISK_TEMPLATES_URL"), templates.RemoteBase)
	url := templates.ArchiveURL(base, repo, Version)
	unavailable := func(why string) error { return templateUnavailable(name, url, why) }
	secure := strings.HasPrefix(url, "https://")
	if !secure {
		return nil, unavailable("templates are downloaded only over https")
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	req.Header.Set("User-Agent", "whisk-cli/"+Version+" ("+runtime.GOOS+")")
	client := runhttp.Client(templateFetch)
	client.CheckRedirect = api.SafeRedirect
	resp, err := client.Do(req)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	defer resp.Body.Close()
	if refused := templateAnswerRefusal(name, url, resp.StatusCode); refused != nil {
		return nil, refused
	}
	tf, err := templates.FromArchive(resp.Body)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	return templates.WriteFiles(dir, tf, slug)
}

func appsCmd(s *session) *cobra.Command {
	apps := appsCommand()
	apps.AddCommand(appsCreateCmd(s), appsListCmd(s), appsInfoCmd(s), appsDeleteCmd(s), appsDeletedCmd(s), appsRestoreCmd(s))
	apps.AddCommand(renameCmd(s), displayNameCmd(s), moveCmd(s), restartCmd(s))
	return apps
}

func appsCreateCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "create <slug>",
		Short: "Create an app: its repository and hostname come back",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := scaffold.CheckSlug(args[0]); err != nil {
				return output.New("INVALID_REQUEST", err.Error(), "Choose 3 to 40 characters of a-z, 0-9 and single hyphens.", nil)
			}
			created, err := createApp(s, args[0])
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"app": created.App, "org": created.OrgSlug}, func(w io.Writer) {
				_, _ = io.WriteString(w, appCreatedText(created))
			})
			return nil
		},
	}
}

func appsListCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the org's apps",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			all, err := api.All(s.ctx, client, endpoints.ListApps, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "apps": all}, func(w io.Writer) {
				s.printer.Table(w, []string{"APP", "STATUS", "REGION", "URL"}, appRows(all))
			})
			return nil
		},
	}
}

func appsInfoCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "info [<slug>]",
		Short: "Show one app",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, slug := range args {
				s.appFlag = slug
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": a}, func(w io.Writer) {
				_, _ = io.WriteString(w, appInfoText(org, a, time.Now(), time.Local))
			})
			return nil
		},
	}
}

func appsDeleteCmd(s *session) *cobra.Command {
	del := appsDeleteCommand(func(cmd *cobra.Command, args []string) error {
		refs, err := parseAppRefs(args, s.org)
		if err != nil {
			return err
		}
		client, _, err := s.client()
		if err != nil {
			return err
		}
		found, err := s.deleteTargets(client, refs)
		if err != nil {
			return err
		}
		return needsHumanDelete(s.dashboard(), uniqueTargets(found))
	})
	del.Flags().Bool("yes", false, "kept for older scripts; the link is printed either way")
	_ = del.Flags().MarkHidden("yes")
	return del
}

func (s *session) deleteTargets(client *api.Client, refs []appRef) ([]deleteTarget, error) {
	return lo.MapErr(refs, func(r appRef, _ int) (deleteTarget, error) {
		a, err := api.Call(s.ctx, client, endpoints.GetApp, r.org, r.app)
		if err != nil {
			return deleteTarget{}, wrap(err)
		}
		return deleteTarget{org: r.org, id: a.ID, slug: a.Slug, name: a.Name}, nil
	})
}

func appsDeletedCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "deleted",
		Short: "List deleted apps that can still be restored",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			all, err := api.All(s.ctx, client, endpoints.ListDeletedApps, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "apps": all}, func(w io.Writer) {
				s.printDeletedApps(w, all)
			})
			return nil
		},
	}
}

func (s *session) printDeletedApps(w io.Writer, all []api.DeletedApp) {
	none := len(all) == 0
	if none {
		fmt.Fprintln(w, "No deleted apps to restore.")
		return
	}
	s.printer.Table(w, []string{"APP", "ID", "DELETED", "GONE AFTER"}, deletedRows(all, time.Local))
}

func appsRestoreCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "restore <id>",
		Short: "Bring back a deleted app, stopped, until its 7 days are up",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			a, asked, err := client.RestoreDeletedApp(s.ctx, org, args[0])
			if err != nil {
				return wrap(err)
			}
			if asked != nil {
				return askedPerson(*asked)
			}
			s.printer.Result(map[string]any{"org": org, "app": a, "restored": true}, func(w io.Writer) {
				fmt.Fprintf(w, "Restored %s/%s. It is stopped: run whisk deploy to start it.\n", org, a.Slug)
			})
			return nil
		},
	}
}
