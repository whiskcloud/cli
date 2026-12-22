//purity:shell

package whisk

import (
	"cmp"
	"context"
	"runtime"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"

	"github.com/whisk-run/contract/apitypes"
)

const missDeadline = 2 * time.Second

func markUsage(root *cobra.Command) {
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return &usageFault{cmd: c, err: err} })
	markArgs(root)
}

func markArgs(c *cobra.Command) {
	if check := c.Args; check != nil {
		c.Args = func(cmd *cobra.Command, args []string) error {
			if err := check(cmd, args); err != nil {
				return argsFault(cmd, err)
			}
			return nil
		}
	}
	for _, sub := range c.Commands() {
		markArgs(sub)
	}
}

func missOf(err error, root *cobra.Command, args []string) (apitypes.CLIMiss, bool) {
	kind, word, cmd := classify(err)
	unclassed := kind == ""
	if unclassed {
		return apitypes.CLIMiss{}, false
	}
	found, rest, _ := root.Find(args)
	at := cmp.Or(cmd, found, root)
	flags := missFlagsOf(at, args)
	n := argCount(flags, rest)
	named := flagNames(flags, args)
	taken := argsTaken(kind, n)
	return apitypes.CLIMiss{Kind: kind, Command: commandPath(root, at), Word: word, Flags: named, Args: taken}, true
}

func helpMiss(root *cobra.Command, args []string) (apitypes.CLIMiss, bool) {
	asked := helpWanted(args)
	if asked {
		return apitypes.CLIMiss{}, false
	}
	cmd, rest, err := root.Find(args)
	if err != nil {
		return apitypes.CLIMiss{}, false
	}
	if cmd == nil {
		return apitypes.CLIMiss{}, false
	}
	groups := onlyGroups(cmd.Runnable(), cmd.HasSubCommands())
	if !groups {
		return apitypes.CLIMiss{}, false
	}
	return unknownSubcommandMiss(root, cmd, args, rest)
}

func unknownSubcommandMiss(root, cmd *cobra.Command, args, rest []string) (apitypes.CLIMiss, bool) {
	flags := missFlagsOf(cmd, args)
	word := firstArg(flags, rest)
	named := namesSubcommand(word)
	if !named {
		return apitypes.CLIMiss{}, false
	}
	return apitypes.CLIMiss{Kind: apitypes.MissUnknownCommand, Command: commandPath(root, cmd), Word: commandToken(word),
		Flags: flagNames(flags, args), Args: argsAfterWord(argCount(flags, rest))}, true
}

func missFlagsOf(cmd *cobra.Command, args []string) missFlags {
	fs := cmd.Flags()
	long := lo.SliceToMap(longAsked(args), func(name string) (string, missFlag) { return name, missFlagOf(fs.Lookup(name)) })
	short := lo.SliceToMap(shortAsked(args), func(letter string) (string, missFlag) { return letter, missFlagOf(fs.ShorthandLookup(letter)) })
	return missFlags{long: long, short: short}
}

func missFlagOf(f *pflag.Flag) missFlag {
	if f == nil {
		return missFlag{}
	}
	return missFlag{name: f.Name, known: true, takesValue: f.NoOptDefVal == ""}
}

func (s *session) reportMiss(m apitypes.CLIMiss) {
	muted := !s.env.ReportMisses || reportsOff(s.env.Getenv)
	if muted {
		return
	}
	report := fromClient(m, Version, s.goos(), runtime.GOARCH, agentOf(s.env.Getenv), s.env.IsTerminal)
	ctx, cancel := context.WithTimeout(s.ctx, missDeadline)
	defer cancel()
	if err := s.prepareQuietly(); err != nil {
		return
	}
	_ = s.clientOrAnonymous().ReportCLIMiss(ctx, report)
}

func (s *session) clientOrAnonymous() *api.Client {
	c, _, err := s.client()
	if err != nil {
		return s.anonymousClient()
	}
	return c
}

func (s *session) prepareQuietly() error {
	ready := s.cfgDir != ""
	if ready {
		return nil
	}
	printer := s.printer
	err := s.prepare()
	s.printer = printer
	return err
}
