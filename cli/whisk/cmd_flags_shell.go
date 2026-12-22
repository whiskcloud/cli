//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) flagsList(*cobra.Command, []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	out, err := api.Call(s.ctx, client, endpoints.AppFlags, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "flags": out.Items, "included": out.Included}, func(w io.Writer) {
		s.printBlocks(w, flagBlocks(out))
	})
	return nil
}

func (s *session) applyFlag(name string, patch flagPatch) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.Call(s.ctx, client, endpoints.AppFlags, org, app)
	if err != nil {
		return wrap(err)
	}
	found, err := declaredFlag(all.Items, org, app, name)
	if err != nil {
		return err
	}
	f, err := api.Send(s.ctx, client, endpoints.SetAppFlag, patch(requestOfFlag(found)), org, app, name)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "flag": f}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("%s is on for %s. Requests carry it within 30 seconds.", f.Name, flagReach(f))}})
	})
	return nil
}

func (s *session) flagsChange(patch flagPatch) func(*cobra.Command, []string) error {
	return func(_ *cobra.Command, args []string) error {
		return s.applyFlag(args[0], patch)
	}
}

func (s *session) flagsSet(cmd *cobra.Command, args []string) error {
	patch, err := flagSetPatch(changedFlags(cmd.Flags()), flagSetValues(cmd.Flags()), args[0])
	if err != nil {
		return err
	}
	return s.applyFlag(args[0], patch)
}

func changedFlags(fs *pflag.FlagSet) map[string]bool {
	return lo.SliceToMap(flagSetNames(), func(n string) (string, bool) { return n, fs.Changed(n) })
}

func flagSetValues(fs *pflag.FlagSet) flagSetOptions {
	people, _ := fs.GetStringSlice("people")
	groups, _ := fs.GetStringSlice("groups")
	team, _ := fs.GetBool("team")
	percent, _ := fs.GetInt("percent")
	previews, _ := fs.GetBool("previews")
	return flagSetOptions{People: people, Groups: groups, Team: team, Percent: percent, Previews: previews}
}

func bindFlagSet(set *cobra.Command) *cobra.Command {
	set.Flags().StringSlice("people", nil, "emails, comma separated")
	set.Flags().StringSlice("groups", nil, "the business's group names, comma separated")
	set.Flags().Bool("team", false, "everyone on the business's team (--team=false to stop)")
	set.Flags().Int("percent", 0, "a share of everyone else signed in, 0 to 100")
	set.Flags().Bool("previews", false, "on in every preview (--previews=false to stop)")
	return set
}

func flagsCmd(s *session) *cobra.Command {
	flags := flagsCommand(s.flagsList)
	flags.AddCommand(
		flagsListCommand(s.flagsList),
		bindFlagSet(flagsSetCommand(s.flagsSet)),
		flagsOnCommand(s.flagsChange(flagsOn)),
		flagsOffCommand(s.flagsChange(flagsOff)))
	return flags
}
