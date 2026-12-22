package whisk

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/words"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

type flagSetOptions struct {
	People   []string
	Groups   []string
	Team     bool
	Percent  int
	Previews bool
}

type flagPatch func(apitypes.AppFlagRequest) apitypes.AppFlagRequest

func flagSetNames() []string {
	return []string{"people", "groups", "team", "percent", "previews"}
}

func flagsCommand(list func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "flags",
		Short: "The app's feature flags and who each is on for",
		Long: `Lists the flags the app's whisk.yaml in force declares and who each is on for. Declare a flag
under flags in whisk.yaml and read X-Whisk-Flags in the app; who it is on for changes here, on the
app's Flags page, or through the API, with no deploy. Requests carry a change within 30 seconds.
Flags need a plan that includes them.`,
		Args: cobra.NoArgs,
		RunE: list,
	}
}

func flagsListCommand(list func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: "list", Short: "List the app's flags and who each is on for", Args: cobra.NoArgs, RunE: list}
}

func flagsSetCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "set <name>",
		Short: "Choose who a flag is on for; options left out keep what was set",
		Long: `Sets who the flag is on for. Each option replaces what was set for it and leaves the rest:

  whisk flags set new-checkout --team                 everyone on the business's team
  whisk flags set new-checkout --people a@example.com,b@example.com
  whisk flags set new-checkout --groups beta          everyone in the business's group beta
  whisk flags set new-checkout --percent 10           10% of everyone else signed in
  whisk flags set new-checkout --previews             on in every preview

--people and --groups replace the list; pass an empty value (--people "") to clear it. A person
keeps their side as the percentage grows. whisk flags on turns a flag on for everyone and whisk
flags off turns it off for everyone.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func flagsOnCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: "on <name>", Short: "Turn a flag on for everyone", Args: cobra.ExactArgs(1), RunE: run}
}

func flagsOffCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: "off <name>", Short: "Turn a flag off for everyone, previews included", Args: cobra.ExactArgs(1), RunE: run}
}

func flagsOn(in apitypes.AppFlagRequest) apitypes.AppFlagRequest {
	return apitypes.AppFlagRequest{People: in.People, Groups: in.Groups, Team: in.Team, Percent: 100, Previews: in.Previews}
}

func flagsOff(apitypes.AppFlagRequest) apitypes.AppFlagRequest {
	return apitypes.AppFlagRequest{People: []string{}, Groups: []string{}}
}

func flagSetPatch(changed map[string]bool, o flagSetOptions, name string) (flagPatch, error) {
	if !lo.SomeBy(flagSetNames(), func(n string) bool { return changed[n] }) {
		return nil, output.New("INVALID_REQUEST", "Say who the flag is on for.", "Pass --team, --people, --groups, --percent or --previews; whisk flags on "+name+" turns it on for everyone.", nil)
	}
	return func(in apitypes.AppFlagRequest) apitypes.AppFlagRequest {
		return apitypes.AppFlagRequest{
			People:   lo.Ternary(changed["people"], splitFlagList(o.People), in.People),
			Groups:   lo.Ternary(changed["groups"], splitFlagList(o.Groups), in.Groups),
			Team:     lo.Ternary(changed["team"], o.Team, in.Team),
			Percent:  lo.Ternary(changed["percent"], o.Percent, in.Percent),
			Previews: lo.Ternary(changed["previews"], o.Previews, in.Previews),
		}
	}, nil
}

func flagNotDeclared(org, app, name string) error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s/%s's whisk.yaml in force declares no flag %s.", org, app, name),
		"Add it under flags in whisk.yaml and deploy; whisk flags lists the declared flags.", map[string]any{"flag": name})
}

func declaredFlag(all []apitypes.AppFlag, org, app, name string) (apitypes.AppFlag, error) {
	i := slices.IndexFunc(all, func(f apitypes.AppFlag) bool { return f.Name == name })
	if i < 0 {
		return apitypes.AppFlag{}, flagNotDeclared(org, app, name)
	}
	return all[i], nil
}

func requestOfFlag(f apitypes.AppFlag) apitypes.AppFlagRequest {
	groups := lo.Map(f.Groups, func(g apitypes.FlagGroup, _ int) string { return g.Name })
	return apitypes.AppFlagRequest{People: append([]string{}, f.People...), Groups: groups, Team: f.Team, Percent: f.Percent, Previews: f.Previews}
}

func splitFlagList(in []string) []string {
	return lo.FilterMap(in, func(v string, _ int) (string, bool) {
		trimmed := strings.TrimSpace(v)
		return trimmed, trimmed != ""
	})
}

func flagReach(f apitypes.AppFlag) string {
	if f.Percent >= 100 {
		return "everyone"
	}
	parts := slices.Concat(
		lo.Ternary(f.Team, []string{"the team"}, nil),
		lo.Ternary(len(f.People) > 0, []string{countOf(len(f.People), "person", "people")}, nil),
		lo.Map(f.Groups, func(g apitypes.FlagGroup, _ int) string { return "group " + g.Name }),
		lo.Ternary(f.Percent > 0, []string{strconv.Itoa(f.Percent) + "% of everyone else"}, nil),
		lo.Ternary(f.Previews, []string{"previews"}, nil),
	)
	if len(parts) == 0 {
		return "nobody"
	}
	return strings.Join(parts, ", ")
}

func countOf(n int, one, many string) string {
	return words.Count(n, one, many)
}

func flagBlocks(out apitypes.AppFlagList) []reportBlock {
	if len(out.Items) == 0 {
		return []reportBlock{{Text: "No flags. Declare one under flags in whisk.yaml and deploy."}}
	}
	table := reportBlock{Header: []string{"NAME", "KIND", "ON FOR", "REMOVE BY"}, Rows: lo.Map(out.Items, func(f apitypes.AppFlag, _ int) []string {
		return []string{f.Name, string(f.Kind), flagReach(f), f.RemoveBy + lo.Ternary(f.Overdue, " (passed)", "")}
	})}
	if out.Included {
		return []reportBlock{table}
	}
	return []reportBlock{table, {Text: "The business's plan does not include flags, so every flag is off. An owner can choose a plan that includes them with whisk billing."}}
}
