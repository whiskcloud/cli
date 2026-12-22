package whisk

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func membersCommand() *cobra.Command {
	return &cobra.Command{Use: "members", Short: "People in the org"}
}

func membersListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List members and guests, invited ones included",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func membersInviteCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "invite <email> --role developer [--guest] [--app <app>]...",
		Short: "Invite a person; prints the link they redeem (a person approves it)",
		Long:  personOnly("Invite a person; prints the link they redeem."),
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func membersRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <email>",
		Short: "Remove a person from the org, every app and every group at once (a person approves it)",
		Long:  personOnly("Remove a person from the org, every app and every group at once."),
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func deployKeysCommand() *cobra.Command {
	return &cobra.Command{Use: "deploy-keys", Short: "Deploy tokens for git push from CI"}
}

func deployKeysCreateCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "create [--label text]",
		Short: "Mint a deploy token; its value is shown once",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func findMember(members []api.Member, email string) (api.Member, bool) {
	for _, m := range members {
		if strings.EqualFold(m.Email, email) && m.Status != "removed" {
			return m, true
		}
	}
	return api.Member{}, false
}

func findGroup(groups []api.Group, name string) (api.Group, bool) {
	for _, g := range groups {
		if strings.EqualFold(g.Name, name) || g.ID == name {
			return g, true
		}
	}
	return api.Group{}, false
}

func memberBlocks(all []api.Member) []reportBlock {
	return []reportBlock{{Header: []string{"EMAIL", "NAME", "ROLE", "KIND", "STATUS", "GROUPS"}, Rows: lo.Map(all, func(m api.Member, _ int) []string {
		return []string{m.Email, orDash(m.Name), string(m.Role), orDash(string(m.Kind)), string(m.Status), fmt.Sprint(len(m.Groups))}
	})}}
}

func inviteRequest(email, name, role string, guest bool, apps []string) (api.Invite, error) {
	req := api.Invite{Email: strings.TrimSpace(email), Name: name, Role: apitypes.Role(role), Apps: apps}
	if !guest {
		return req, nil
	}
	if len(apps) == 0 {
		return api.Invite{}, output.New("INVALID_REQUEST", "A guest opens only the apps they are given, so name at least one.", "Add --app <app> for each app they work on.", map[string]any{"email": req.Email})
	}
	return api.Invite{Email: req.Email, Name: name, Role: req.Role, Kind: apitypes.KindGuest, Apps: apps}, nil
}

func invitedBlocks(m api.Member) []reportBlock {
	invited := reportBlock{Text: fmt.Sprintf("Invited %s as %s%s.", m.Email, m.Role, kindSuffix(m.Kind))}
	if m.InviteURL != "" {
		return []reportBlock{invited, {Text: "Send them this link: " + m.InviteURL}}
	}
	return []reportBlock{invited}
}

func notAMember(email, org string) error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s is not a member of %s.", email, org), "whisk members list shows who is.", map[string]any{"email": email})
}

func subjectRefusal(f subjectFlags) error {
	chosen := lo.Count([]bool{f.Group != "", f.User != "", f.Everyone}, true)
	switch {
	case chosen != 1:
		return output.New("INVALID_REQUEST", "Name exactly one subject.", "Pass --group <name>, --user <email> or --everyone.", nil)
	case f.Audience != "team" && f.Audience != "customer":
		return output.New("INVALID_REQUEST", fmt.Sprintf("--audience %q is not an audience.", f.Audience), "Pass --audience team or --audience customer.", nil)
	}
	return nil
}

func subjectKindOf(f subjectFlags) apitypes.SubjectKind {
	switch {
	case f.Everyone:
		return apitypes.SubjectEveryone
	case f.Group != "":
		return apitypes.SubjectGroup
	}
	return apitypes.SubjectUser
}

func groupGrant(groups []api.Group, org string, f subjectFlags) (api.Grant, error) {
	g, ok := findGroup(groups, f.Group)
	if !ok {
		return api.Grant{}, output.New("NOT_FOUND", fmt.Sprintf("%s has no group named %s.", org, f.Group), "Create the group in the dashboard under People, or check the name.", map[string]any{"group": f.Group})
	}
	return api.Grant{SubjectKind: apitypes.SubjectGroup, SubjectID: g.ID, Audience: apitypes.Audience(f.Audience), Label: g.Name}, nil
}

func userGrant(members []api.Member, org string, f subjectFlags) (api.Grant, error) {
	m, ok := findMember(members, f.User)
	if !ok {
		return api.Grant{}, output.New("NOT_FOUND", fmt.Sprintf("%s is not a member of %s.", f.User, org), "Invite them first with whisk members invite "+f.User+".", map[string]any{"email": f.User})
	}
	return api.Grant{SubjectKind: apitypes.SubjectUser, SubjectID: m.UserID, Audience: apitypes.Audience(f.Audience), Label: m.Email}, nil
}

func deployKeyText(k api.DeployKey) string {
	return fmt.Sprintf("Deploy key %s (%s), shown once:\n%s\nGit: %s\nUse it as the password with username whisk, or set WHISK_TOKEN in CI and run whisk deploy.", k.Token.ID, k.Token.Label, k.Value, k.GitURL)
}

func personOnly(what string) string {
	return what + "\n\nA person approves this before it happens. The command prints a link (exit 2, NEEDS_HUMAN)\n" +
		"for the person to open signed in, where they approve or decline exactly this change; on a\n" +
		"terminal it waits for them. whisk requests show <id> --wait prints the result later."
}

func kindSuffix(kind apitypes.MemberKind) string {
	if kind == apitypes.KindGuest {
		return " (guest)"
	}
	return ""
}

type subjectFlags struct {
	Group    string
	User     string
	Everyone bool
	Audience string
}

func sameSubject(a, b api.Grant) bool {
	return a.SubjectKind == b.SubjectKind && a.SubjectID == b.SubjectID
}

func withGrant(grants []api.Grant, g api.Grant) []api.Grant {
	if slices.ContainsFunc(grants, func(x api.Grant) bool { return sameSubject(x, g) && x.Audience == g.Audience }) {
		return grants
	}
	return slices.Concat([]api.Grant{}, grants, []api.Grant{g})
}

func withoutSubject(grants []api.Grant, g api.Grant, audience string) (kept []api.Grant, removed int) {
	others := lo.Filter(grants, func(x api.Grant, _ int) bool {
		return !sameSubject(x, g) || audience != "" && x.Audience != apitypes.Audience(audience)
	})
	return others, len(grants) - len(others)
}

func accessBlocks(a api.Access) []reportBlock {
	if len(a.Grants) == 0 {
		return []reportBlock{{Text: "Nobody can open this app. Grant access with whisk access grant --everyone, --group <name> or --user <email>."}}
	}
	return []reportBlock{{Header: []string{"KIND", "WHO", "AUDIENCE"}, Rows: lo.Map(a.Grants, func(g api.Grant, _ int) []string {
		return []string{string(g.SubjectKind), orDash(g.Label), string(g.Audience)}
	})}}
}

func grantRequest(cur []api.Grant, g api.Grant) (apitypes.AccessRequest, bool) {
	return apitypes.AccessRequest{Add: []api.Grant{g}}, len(withGrant(cur, g)) == len(cur)
}

func revokeSubject(f subjectFlags) subjectFlags {
	return subjectFlags{Group: f.Group, User: f.User, Everyone: f.Everyone, Audience: lo.Ternary(f.Audience == "", "team", f.Audience)}
}

func revokeRequest(cur []api.Grant, g api.Grant, audience, app string) (apitypes.AccessRequest, error) {
	_, removed := withoutSubject(cur, g, audience)
	return apitypes.AccessRequest{Remove: []api.Grant{{SubjectKind: g.SubjectKind, SubjectID: g.SubjectID, Audience: apitypes.Audience(audience)}}},
		lo.Ternary[error](removed == 0, output.New("NOT_FOUND", fmt.Sprintf("%s has no grant on %s.", orDash(g.Label), app), "whisk access show lists the grants.", map[string]any{"subject": g}), nil)
}

func onlyNamed(only []string) error {
	return lo.Ternary[error](len(only) == 0, output.New("INVALID_REQUEST", "Name who may open the app.", "Pass --only me, --only <email>, --only <group> or --only everyone.", nil), nil)
}

func onlyFlags(who, me, audience string) subjectFlags {
	switch {
	case who == "me":
		return subjectFlags{User: me, Audience: audience}
	case who == "everyone":
		return subjectFlags{Everyone: true, Audience: audience}
	case strings.Contains(who, "@"):
		return subjectFlags{User: who, Audience: audience}
	}
	return subjectFlags{Group: who, Audience: audience}
}
