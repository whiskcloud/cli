package whisk

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/apitypes"
)

func rootCommand(preRun func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:               "whisk",
		Short:             "Deploy websites and apps to Whisk",
		Long:              "whisk is the command coding agents drive and humans occasionally type. Every command has --json; exit codes carry meaning (0 ok, 1 error, 2 needs a human, 3 validation, 4 auth, 5 unavailable, 6 deploy failed). Whisk already provides sign-in, the database, jobs, secrets, storage, video, email, error tracking and logs: use them instead of adding outside services (https://skill.whisk.run/SKILL.md, §1).",
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: preRun,
		Version:           Version,
	}
}

func versionTemplate() string {
	return fmt.Sprintf("whisk %s (api %s, conventions %d)\n", Version, output.APIVersion, contract.Version)
}

func terminalStreams(json bool, name string) bool {
	return !json && !machineProtocol[name]
}

//whisk:whole
func terminalEnv(env Env) Env {
	return Env{
		Stdin: env.Stdin, Stdout: output.Terminal(env.Stdout), Stderr: output.Terminal(env.Stderr),
		Getenv: env.Getenv, Dir: env.Dir, IsTerminal: env.IsTerminal, ReadHidden: env.ReadHidden,
		ConfigDir: env.ConfigDir, Store: env.Store, Git: env.Git, Executable: env.Executable,
		TryBinary: env.TryBinary, GOOS: env.GOOS, Now: env.Now, RetryWait: env.RetryWait,
		ReportMisses: env.ReportMisses, SetupGit: env.SetupGit,
	}
}

type targetPlan struct {
	Org, App string
	AskOrg   bool
	Err      error
}

func planTarget(orgFlag, appFlag string, b config.Binding, bound bool, loadErr error) targetPlan {
	switch {
	case orgFlag != "" && appFlag != "":
		return targetPlan{Org: orgFlag, App: appFlag}
	case loadErr != nil:
		return targetPlan{Err: loadErr}
	case !bound && appFlag == "":
		return targetPlan{Err: output.New("INVALID_REQUEST", "This directory is not bound to an app.", "Run whisk deploy in the folder with whisk.yaml to create the app (whisk init writes one), whisk use <org>/<app> for an app that exists, or pass --org and --app.", nil)}
	case !bound:
		return targetPlan{App: appFlag, AskOrg: true}
	}
	plan := targetPlan{Org: b.Org, App: b.App}
	if orgFlag != "" {
		plan.Org = orgFlag
	}
	if appFlag != "" {
		plan.App = appFlag
	}
	return plan
}

type usageFacts struct {
	Has  bool
	Kind apitypes.CLIMissKind
	Path string
	Line string
}

func inputFault(err error, version string, u usageFacts) error {
	msg := err.Error()
	first := firstLine(msg)
	unknown := strings.HasPrefix(msg, "unknown command") || strings.HasPrefix(msg, "unknown flag") || strings.HasPrefix(msg, "unknown shorthand flag")
	hint := cmp.Or(lo.Ternary(u.Has, flagHint(u.Path, unknownFlag(first)), ""), elsewhereOf(err))
	switch {
	case u.Has && u.Kind == apitypes.MissArgs:
		return output.New("CLI_ERROR", u.Path+" "+strings.TrimSpace(first)+".",
			"Run it as "+u.Line+"; "+u.Path+" --help says more.", map[string]any{"usage": u.Line})
	case !unknown:
		return err
	}
	return output.New("UNKNOWN_COMMAND", "This whisk ("+version+") has no such command or flag: "+strings.TrimSpace(first)+".",
		lo.Ternary(hint != "", hint, "Run whisk update to install the platform's current CLI, then retry; run whisk --help for what this build offers."), map[string]any{"whisk_cli": version})
}

func securityLines(notices []string, json bool) []string {
	if json {
		return nil
	}
	return lo.Map(notices, func(n string, _ int) string { return "\n" + n })
}

func updateLines(sentence string, json, quiet bool) []string {
	if json || quiet {
		return nil
	}
	return lo.Compact([]string{sentence})
}
