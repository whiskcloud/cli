package whisk

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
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
	return targetPlan{Org: cmp.Or(orgFlag, b.Org), App: cmp.Or(appFlag, b.App)}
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
		return usageAnswer(u.Path+" "+strings.TrimSpace(first)+".", u)
	case u.Has && !unknown:
		return usageAnswer(u.Path+": "+strings.TrimSpace(first)+".", u)
	case !unknown:
		return err
	}
	return output.New("UNKNOWN_COMMAND", "This whisk ("+version+") has no such command or flag: "+strings.TrimSpace(first)+".",
		lo.Ternary(hint != "", hint, "Run whisk update to install the platform's current CLI, then retry; run whisk --help for what this build offers."), map[string]any{"whisk_cli": version})
}

func usageAnswer(message string, u usageFacts) error {
	return output.New("CLI_ERROR", message, "Run it as "+u.Line+"; "+u.Path+" --help says more.", map[string]any{"usage": u.Line})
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

func unknownFlag(msg string) string {
	if rest, ok := strings.CutPrefix(msg, "unknown flag: "); ok {
		name, _, _ := strings.Cut(strings.TrimSpace(rest), "=")
		return name
	}
	if rest, ok := strings.CutPrefix(msg, "unknown shorthand flag: "); ok {
		if len(rest) >= 3 && rest[0] == '\'' && rest[2] == '\'' {
			return "-" + rest[1:2]
		}
	}
	return ""
}

func flagHint(command, flag string) string {
	switch {
	case flag == "--output" || flag == "--format" || flag == "-o":
		return "whisk has no " + flag + ": machine output is --json, one JSON object on stdout. Run " + command + " --json."
	case command == "whisk status" && (flag == "--env" || flag == "--environment"):
		return "whisk status shows the app as a whole and its current deploy, with no --env; run whisk envs list for every environment's state, URL and live deploy."
	}
	return ""
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}

func sameAPI(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(b, "/"))
}

func withAPI(cfg config.Config, api string) config.Config {
	return config.Config{API: cmp.Or(api, cfg.API), Profile: cfg.Profile, Telemetry: cfg.Telemetry, Dashboard: cfg.Dashboard}
}

func jsonAsked(already bool, args []string) bool {
	return !already && hasJSONFlag(args)
}

type clientPlan struct {
	Base  string
	Bound bool
}

func planClient(profile, cfgAPI string, cred config.Credential, found bool, envToken, envAPI string) (clientPlan, error) {
	if !found || cred.Token == "" {
		return clientPlan{}, output.New("AUTH_REQUIRED", "No token for profile "+profile+".", "Run whisk login, or set WHISK_TOKEN.", map[string]any{"profile": profile})
	}
	if cred.API != "" && envToken == "" && envAPI != "" && !sameAPI(cred.API, cfgAPI) {
		return clientPlan{}, output.New("AUTH_REQUIRED", "The token stored for profile "+profile+" was issued by "+cred.API+", and WHISK_API points at "+cfgAPI+"; it is not sent there.",
			"Run whisk login with WHISK_API set to sign in to "+cfgAPI+" under another profile (--profile or WHISK_PROFILE), set WHISK_TOKEN to a token for it, or unset WHISK_API.",
			map[string]any{"profile": profile, "token_api": cred.API, "api": cfgAPI})
	}
	return clientPlan{Base: cmp.Or(cred.API, cfgAPI), Bound: cred.PrivateKey != "" && envToken == ""}, nil
}

func needsHumanLogin(ae *api.Error) *output.Error {
	if ae.Code != "BUSINESS_NOT_IN_LOGIN" {
		return nil
	}
	link, _ := ae.Details["url"].(string)
	if link == "" {
		return nil
	}
	named, _ := ae.Details["org_name"].(string)
	slug, _ := ae.Details["org"].(string)
	name := cmp.Or(named, slug)
	details := lo.Assign(map[string]any{"reason": ae.Code}, ae.Details)
	return &output.Error{Code: "NEEDS_HUMAN", Message: ae.Message,
		Fix:     "Ask the person to open this link signed in, check the login is theirs and tap Add " + name + ", then run the command again. No new login is needed.",
		Docs:    "https://skill.whisk.run/errors/BUSINESS_NOT_IN_LOGIN",
		Details: details, Status: ae.Status}
}

func outputModes(json, quiet, terminal bool, noColor string) (bool, bool) {
	return quiet || json, terminal && !json && noColor == ""
}
