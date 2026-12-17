package whisk

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/words"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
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

func (s *session) setFlag(name string, change func(*apitypes.AppFlagRequest)) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.Call(s.ctx, client, endpoints.AppFlags, org, app)
	if err != nil {
		return wrap(err)
	}
	i := slices.IndexFunc(all.Items, func(f apitypes.AppFlag) bool { return f.Name == name })
	if i < 0 {
		return output.New("NOT_FOUND", fmt.Sprintf("%s/%s's whisk.yaml in force declares no flag %s.", org, app, name),
			"Add it under flags in whisk.yaml and deploy; whisk flags lists the declared flags.", map[string]any{"flag": name})
	}
	in := requestOfFlag(all.Items[i])
	change(&in)
	f, err := api.Send(s.ctx, client, endpoints.SetAppFlag, in, org, app, name)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "flag": f}, func(w io.Writer) {
		fmt.Fprintf(w, "%s is on for %s. Requests carry it within 30 seconds.\n", f.Name, flagReach(f))
	})
	return nil
}

func requestOfFlag(f apitypes.AppFlag) apitypes.AppFlagRequest {
	groups := make([]string, 0, len(f.Groups))
	for _, g := range f.Groups {
		groups = append(groups, g.Name)
	}
	return apitypes.AppFlagRequest{People: append([]string{}, f.People...), Groups: groups, Team: f.Team, Percent: f.Percent, Previews: f.Previews}
}

func splitFlagList(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func flagReach(f apitypes.AppFlag) string {
	if f.Percent >= 100 {
		return "everyone"
	}
	var parts []string
	if f.Team {
		parts = append(parts, "the team")
	}
	if n := len(f.People); n > 0 {
		parts = append(parts, countOf(n, "person", "people"))
	}
	for _, g := range f.Groups {
		parts = append(parts, "group "+g.Name)
	}
	if f.Percent > 0 {
		parts = append(parts, strconv.Itoa(f.Percent)+"% of everyone else")
	}
	if f.Previews {
		parts = append(parts, "previews")
	}
	if len(parts) == 0 {
		return "nobody"
	}
	return strings.Join(parts, ", ")
}

func countOf(n int, one, many string) string {
	return words.Count(n, one, many)
}

func printFlags(s *session, w io.Writer, out apitypes.AppFlagList) {
	if len(out.Items) == 0 {
		fmt.Fprintln(w, "No flags. Declare one under flags in whisk.yaml and deploy.")
		return
	}
	rows := make([][]string, 0, len(out.Items))
	for _, f := range out.Items {
		removeBy := f.RemoveBy
		if f.Overdue {
			removeBy += " (passed)"
		}
		rows = append(rows, []string{f.Name, string(f.Kind), flagReach(f), removeBy})
	}
	s.printer.Table(w, []string{"NAME", "KIND", "ON FOR", "REMOVE BY"}, rows)
	if !out.Included {
		fmt.Fprintln(w, "The business's plan does not include flags, so every flag is off. An owner can choose a plan that includes them with whisk billing.")
	}
}
