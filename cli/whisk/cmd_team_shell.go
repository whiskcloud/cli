//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func membersCmd(s *session) *cobra.Command {
	members := membersCommand()

	list := membersListCommand(s.listMembers)
	invite := membersInviteSub(s)
	remove := membersRemoveCommand(s.removeMember)
	members.AddCommand(list, invite, remove)
	return members
}

func (s *session) listMembers(cmd *cobra.Command, args []string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListMembers, org)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "members": all}, func(w io.Writer) { s.printBlocks(w, memberBlocks(all)) })
	return nil
}

func membersInviteSub(s *session) *cobra.Command {
	invite := membersInviteCommand(s.runInvite)
	invite.Flags().String("role", "member", "owner, admin, developer, billing or member")
	invite.Flags().String("name", "", "the person's name")
	invite.Flags().Bool("guest", false, "invite as a guest (outside the company): a developer or member who opens only the apps given with --app")
	invite.Flags().StringArray("app", nil, "an app they may open, by slug; repeat for more (a guest needs one)")
	return invite
}

func (s *session) runInvite(cmd *cobra.Command, args []string) error {
	guest, _ := cmd.Flags().GetBool("guest")
	apps, _ := cmd.Flags().GetStringArray("app")
	return s.invite(args[0], flagText(cmd, "name"), flagText(cmd, "role"), guest, apps)
}

func (s *session) removeMember(cmd *cobra.Command, args []string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListMembers, org)
	if err != nil {
		return wrap(err)
	}
	m, ok := findMember(all, args[0])
	if !ok {
		return notAMember(args[0], org)
	}
	asked, err := client.RemoveMember(s.ctx, org, m.ID)
	if err != nil {
		return wrap(err)
	}
	if err := s.approvedRemoval(client, org, asked); err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": org, "email": m.Email, "removed": true}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("Removed %s from %s.", m.Email, org)}})
	})
	return nil
}

func (s *session) invite(email, name, role string, guest bool, apps []string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	req, err := inviteRequest(email, name, role, guest, apps)
	if err != nil {
		return err
	}
	sent, asked, err := client.InviteMember(s.ctx, org, req)
	if err != nil {
		return wrap(err)
	}
	m, err := s.approvedMember(client, org, sent, asked)
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": org, "member": m, "invite_url": m.InviteURL}, func(w io.Writer) { s.printBlocks(w, invitedBlocks(m)) })
	return nil
}

func (s *session) approvedMember(client *api.Client, org string, sent api.Member, asked *api.PersonRequest) (api.Member, error) {
	if asked == nil {
		return sent, nil
	}
	done, err := s.awaitPerson(client, org, asked)
	if err != nil {
		return api.Member{}, err
	}
	m := sent
	if err := resultInto(done, &m); err != nil {
		return api.Member{}, err
	}
	return m, nil
}

func (s *session) approvedRemoval(client *api.Client, org string, asked *api.PersonRequest) error {
	if asked == nil {
		return nil
	}
	_, err := s.awaitPerson(client, org, asked)
	return err
}

func (s *session) resolveSubject(client *api.Client, org string, f subjectFlags) (api.Grant, error) {
	if refused := subjectRefusal(f); refused != nil {
		return api.Grant{}, refused
	}
	kind := subjectKindOf(f)
	switch kind {
	case apitypes.SubjectEveryone:
		return api.Grant{SubjectKind: apitypes.SubjectEveryone, Audience: apitypes.Audience(f.Audience), Label: "Everyone in the org"}, nil
	case apitypes.SubjectGroup:
		groups, err := api.All(s.ctx, client, endpoints.ListGroups, org)
		if err != nil {
			return api.Grant{}, wrap(err)
		}
		return groupGrant(groups, org, f)
	case apitypes.SubjectCustomer, apitypes.SubjectUser:
	}
	members, err := api.All(s.ctx, client, endpoints.ListMembers, org)
	if err != nil {
		return api.Grant{}, wrap(err)
	}
	return userGrant(members, org, f)
}

func printAccess(p output.Printer, w io.Writer, a api.Access) {
	printReportBlocks(p, w, accessBlocks(a))
}

func deployKeysCmd(s *session) *cobra.Command {
	keys := deployKeysCommand()
	create := deployKeysCreateCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		k, err := client.CreateDeployKey(s.ctx, org, app, flagText(cmd, "label"))
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "token": k.Token, "value": k.Value, "git_url": k.GitURL}, func(w io.Writer) { s.printBlocks(w, []reportBlock{{Text: deployKeyText(k)}}) })
		return nil
	})
	create.Flags().String("label", "", "what the key is for, e.g. \"github actions\"")
	keys.AddCommand(create)
	return keys
}
