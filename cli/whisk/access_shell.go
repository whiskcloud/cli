//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) setAccess(client *api.Client, org, app string, change apitypes.AccessRequest) (api.Access, error) {
	updated, asked, err := client.SetAccess(s.ctx, org, app, change)
	if err != nil {
		return updated, wrap(err)
	}
	if asked == nil {
		return updated, nil
	}
	done, err := s.awaitPerson(client, org, asked)
	if err != nil {
		return updated, err
	}
	return updated, resultInto(done, &updated)
}

func accessCmd(s *session) *cobra.Command {
	access := &cobra.Command{Use: "access", Short: "Who can open the app"}
	access.AddCommand(accessShowCmd(s), accessSetCmd(s), accessGrantCmd(s), accessRevokeCmd(s))
	return access
}

func addSubjectFlags(c *cobra.Command, f *subjectFlags, audience string) {
	c.Flags().StringVar(&f.Group, "group", "", "a group by name")
	c.Flags().StringVar(&f.User, "user", "", "a member by email")
	c.Flags().BoolVar(&f.Everyone, "everyone", false, "everyone in the org")
	c.Flags().StringVar(&f.Audience, "audience", audience, "team or customer")
}

func addOnlyFlags(c *cobra.Command, only *[]string, audience *string) {
	c.Flags().StringArrayVar(only, "only", nil, "me, a member's email, a group's name or everyone; repeat for more")
	c.Flags().StringVar(audience, "audience", "team", "team or customer")
}

func accessShowCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "List the grants",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			a, err := client.GetAccess(s.ctx, org, app)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "access": a}, func(w io.Writer) { printAccess(s.printer, w, a) })
			return nil
		},
	}
}

func accessGrantCmd(s *session) *cobra.Command {
	var flags subjectFlags
	grant := &cobra.Command{
		Use:   "grant --group <name> | --user <email> | --everyone [--audience team|customer]",
		Short: "Let a group, a person or everyone open the app (a person approves it)",
		Long:  personOnly("Let a group, a person or everyone open the app."),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			g, err := s.resolveSubject(client, org, flags)
			if err != nil {
				return err
			}
			cur, err := client.GetAccess(s.ctx, org, app)
			if err != nil {
				return wrap(err)
			}
			change, already := grantRequest(cur.Grants, g)
			if already {
				s.printer.Result(map[string]any{"org": org, "app": app, "access": cur, "changed": false}, func(w io.Writer) {
					fmt.Fprintf(w, "%s can already open %s as %s.\n", orDash(g.Label), app, g.Audience)
				})
				return nil
			}
			updated, err := s.setAccess(client, org, app, change)
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "access": updated, "changed": true, "granted": g}, func(w io.Writer) {
				fmt.Fprintf(w, "%s can now open %s as %s.\n", orDash(g.Label), app, g.Audience)
			})
			return nil
		},
	}
	addSubjectFlags(grant, &flags, "team")
	return grant
}

func accessRevokeCmd(s *session) *cobra.Command {
	var flags subjectFlags
	revoke := &cobra.Command{
		Use:   "revoke --group <name> | --user <email> | --everyone [--audience team|customer]",
		Short: "Stop a group, a person or everyone opening the app (a person approves it)",
		Long:  personOnly("Stop a group, a person or everyone opening the app."),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			g, err := s.resolveSubject(client, org, revokeSubject(flags))
			if err != nil {
				return err
			}
			cur, err := client.GetAccess(s.ctx, org, app)
			if err != nil {
				return wrap(err)
			}
			change, err := revokeRequest(cur.Grants, g, flags.Audience, app)
			if err != nil {
				return err
			}
			updated, err := s.setAccess(client, org, app, change)
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "access": updated, "changed": true, "revoked": g}, func(w io.Writer) {
				fmt.Fprintf(w, "%s can no longer open %s.\n", orDash(g.Label), app)
			})
			return nil
		},
	}
	addSubjectFlags(revoke, &flags, "")
	return revoke
}

func accessSetCmd(s *session) *cobra.Command {
	var only []string
	var audience string
	set := &cobra.Command{
		Use:   "set --only <me|email|group|everyone> [--only ...] [--audience team|customer]",
		Short: "Make these the only ones who can open the app, in one change (a person approves it)",
		Long:  personOnly("Make the people and groups named with --only the only ones who can open the app, in one change.\nme is you; everyone is everyone in the business."),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			grants, err := s.resolveOnly(client, org, only, audience)
			if err != nil {
				return err
			}
			updated, err := s.setAccess(client, org, app, apitypes.AccessRequest{Grants: grants})
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "access": updated, "changed": true}, func(w io.Writer) {
				fmt.Fprintf(w, "Who can open %s now:\n", app)
				printAccess(s.printer, w, updated)
			})
			return nil
		},
	}
	addOnlyFlags(set, &only, &audience)
	return set
}

func (s *session) resolveOnly(client *api.Client, org string, only []string, audience string) ([]api.Grant, error) {
	if err := onlyNamed(only); err != nil {
		return nil, err
	}
	me, err := s.myEmail(client, lo.Contains(only, "me"))
	if err != nil {
		return nil, err
	}
	return lo.MapErr(only, func(who string, _ int) (api.Grant, error) {
		return s.resolveSubject(client, org, onlyFlags(who, me, audience))
	})
}

func (s *session) myEmail(client *api.Client, needed bool) (string, error) {
	if !needed {
		return "", nil
	}
	who, err := api.Call(s.ctx, client, endpoints.Whoami)
	return who.User.Email, wrap(err)
}
