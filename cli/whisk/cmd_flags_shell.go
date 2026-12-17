//purity:shell

package whisk

import (
	"io"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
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
		printFlags(s, w, out)
	})
	return nil
}

func (s *session) applyFlag(name string, patch flagPatch) error {
	return s.setFlag(name, func(in *apitypes.AppFlagRequest) { *in = patch(*in) })
}

func (s *session) flagsChange(patch flagPatch) func(*cobra.Command, []string) error {
	return func(_ *cobra.Command, args []string) error {
		return s.applyFlag(args[0], patch)
	}
}

func (s *session) flagsSet(o *flagSetOptions) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		patch, err := flagSetPatch(changedFlags(cmd.Flags()), *o, args[0])
		if err != nil {
			return err
		}
		return s.applyFlag(args[0], patch)
	}
}

func changedFlags(fs *pflag.FlagSet) map[string]bool {
	return lo.SliceToMap(flagSetNames(), func(n string) (string, bool) { return n, fs.Changed(n) })
}

func bindFlagSet(set *cobra.Command, o *flagSetOptions) *cobra.Command {
	set.Flags().StringSliceVar(&o.People, "people", nil, "emails, comma separated")
	set.Flags().StringSliceVar(&o.Groups, "groups", nil, "the business's group names, comma separated")
	set.Flags().BoolVar(&o.Team, "team", false, "everyone on the business's team (--team=false to stop)")
	set.Flags().IntVar(&o.Percent, "percent", 0, "a share of everyone else signed in, 0 to 100")
	set.Flags().BoolVar(&o.Previews, "previews", false, "on in every preview (--previews=false to stop)")
	return set
}

func flagsCmd(s *session) *cobra.Command {
	o := &flagSetOptions{}
	flags := flagsCommand(s.flagsList)
	flags.AddCommand(
		flagsListCommand(s.flagsList),
		bindFlagSet(flagsSetCommand(s.flagsSet(o)), o),
		flagsOnCommand(s.flagsChange(flagsOn)),
		flagsOffCommand(s.flagsChange(flagsOff)))
	return flags
}
