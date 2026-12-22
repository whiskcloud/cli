//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) secretScope(scope string) (string, string, error) {
	org, err := s.org()
	if err != nil {
		return "", "", err
	}
	switch scope {
	case "org":
		return org, "", nil
	case "", "app":
		return appScope(scope, org, s.appIfBound())
	}
	return "", "", unknownScope(scope)
}

func flagText(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func secretsCmd(s *session) *cobra.Command {
	secrets := secretsCommand()
	secrets.PersistentFlags().String("scope", "", "org for org-scoped secrets, app for the bound app (default: app when bound, else org)")

	list := secretsListCommand(s.listSecretsRun)
	declare := secretsDeclareCommand(s.declareSecret)
	set := secretsSetCmd(s)
	link := secretsLinkCommand(s.linkSecret)
	versions := secretsVersionsCommand(s.secretVersions)
	rollback := secretsRollbackSub(s)
	share := secretsShareSub(s)
	del := secretsDeleteCommand(s.deleteSecret)
	reads := secretsReadsSub(s)

	secrets.AddCommand(list, declare, set, link, versions, rollback, share, del, reads, secretAppsCmd(s))
	return secrets
}

func (s *session) scopedClient(cmd *cobra.Command) (string, string, *api.Client, error) {
	org, app, err := s.secretScope(flagText(cmd, "scope"))
	if err != nil {
		return "", "", nil, err
	}
	client, _, err := s.client()
	if err != nil {
		return "", "", nil, err
	}
	return org, app, client, nil
}

func (s *session) listSecretsRun(cmd *cobra.Command, args []string) error {
	org, app, client, err := s.scopedClient(cmd)
	if err != nil {
		return err
	}
	all, err := s.listSecrets(client, org, app, orgListing(app))
	if err != nil {
		return wrap(err)
	}
	slugs, err := s.appSlugs(client, org, needsHolders(app, all))
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "secrets": all, "url": secretsURL(s.dashboard(), org, app)}, func(w io.Writer) {
		s.printBlocks(w, secretBlocks(all, app, secretsURL(s.dashboard(), org, app), slugs, time.Local))
	})
	return nil
}

func (s *session) declareSecret(cmd *cobra.Command, args []string) error {
	org, app, client, err := s.scopedClient(cmd)
	if err != nil {
		return err
	}
	sec, err := client.DeclareSecret(s.ctx, org, declaration(args[0], app))
	if err != nil {
		return wrap(err)
	}
	url := secretsURL(s.dashboard(), org, app)
	s.printer.Result(map[string]any{"org": org, "app": app, "secret": sec, "url": url}, func(w io.Writer) { s.printBlocks(w, []reportBlock{{Text: declaredSentence(sec, url)}}) })
	return nil
}

func (s *session) linkSecret(cmd *cobra.Command, args []string) error {
	org, app, err := s.secretScope(flagText(cmd, "scope"))
	if err != nil {
		return err
	}
	url := keyURL(secretsURL(s.dashboard(), org, app), args[0])
	s.printer.Result(map[string]any{"org": org, "app": app, "name": args[0], "url": url}, func(w io.Writer) { s.printBlocks(w, []reportBlock{{Text: "Set " + args[0] + " at " + url}}) })
	return nil
}

func (s *session) secretVersions(cmd *cobra.Command, args []string) error {
	org, app, client, err := s.scopedClient(cmd)
	if err != nil {
		return err
	}
	all, err := client.SecretVersions(s.ctx, org, args[0], app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "name": args[0], "versions": all}, func(w io.Writer) { s.printBlocks(w, versionBlocks(args[0], all, time.Local)) })
	return nil
}

func secretsRollbackSub(s *session) *cobra.Command {
	rollback := secretsRollbackCommand(s.rollbackSecret)
	rollback.Flags().Int("to", 0, "version to make current")
	return rollback
}

func (s *session) rollbackSecret(cmd *cobra.Command, args []string) error {
	to, _ := cmd.Flags().GetInt("to")
	if err := versionNamed(to, args[0]); err != nil {
		return err
	}
	org, app, client, err := s.scopedClient(cmd)
	if err != nil {
		return err
	}
	sec, err := client.RollbackSecret(s.ctx, org, args[0], to, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "secret": sec}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("%s is now version %d; apps that read it restart.", sec.Name, sec.Version)}})
	})
	return nil
}

func secretsShareSub(s *session) *cobra.Command {
	share := secretsShareCommand(s.shareSecret)
	share.Flags().String("from", "", "the app that already has the value")
	return share
}

func (s *session) shareSecret(cmd *cobra.Command, args []string) error {
	from := flagText(cmd, "from")
	if err := sourceNamed(from, args[0]); err != nil {
		return err
	}
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	out, err := client.ShareSecret(s.ctx, org, args[0], from)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "from": from, "secret": out.Secret, "apps": out.Apps}, func(w io.Writer) { s.printBlocks(w, sharedBlocks(out.Secret.Name, from, out.Apps)) })
	return nil
}

func (s *session) deleteSecret(cmd *cobra.Command, args []string) error {
	org, app, client, err := s.scopedClient(cmd)
	if err != nil {
		return err
	}
	if err := client.DeleteSecret(s.ctx, org, args[0], app); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "name": args[0], "deleted": true}, func(w io.Writer) { s.printBlocks(w, []reportBlock{{Text: "Deleted " + args[0] + "."}}) })
	return nil
}

func secretsReadsSub(s *session) *cobra.Command {
	reads := secretsReadsCommand(s.secretReads)
	reads.Flags().String("since", "30d", "how far back: a duration (6h, 7d) or an RFC 3339 time")
	return reads
}

func (s *session) secretReads(cmd *cobra.Command, args []string) error {
	since := flagText(cmd, "since")
	from, err := parseSince(localZone(), since, time.Now())
	if err != nil {
		return sinceFlagError(since)
	}
	org, app, client, err := s.scopedClient(cmd)
	if err != nil {
		return err
	}
	all, err := client.SecretReads(s.ctx, org, args[0], app, from)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "name": args[0], "since": from.UTC(), "reads": all}, func(w io.Writer) { s.printBlocks(w, readBlocks(args[0], from, all, time.Local)) })
	return nil
}

func (s *session) listSecrets(client *api.Client, org, app string, orgWide bool) ([]api.Secret, error) {
	if orgWide {
		return api.All(s.ctx, client, endpoints.ListOrgSecrets, org)
	}
	return api.All(s.ctx, client, endpoints.ListAppSecrets, org, app)
}

func (s *session) appSlugs(client *api.Client, org string, want bool) (map[string]string, error) {
	if !want {
		return map[string]string{}, nil
	}
	apps, err := api.All(s.ctx, client, endpoints.ListApps, org)
	if err != nil {
		return nil, wrap(err)
	}
	return lo.SliceToMap(apps, func(a api.App) (string, string) { return a.ID, a.Slug }), nil
}
