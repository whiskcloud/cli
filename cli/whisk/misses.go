package whisk

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/apitypes"
)

type usageFault struct {
	cmd  *cobra.Command
	kind apitypes.CLIMissKind
	err  error
}

func (u *usageFault) Error() string { return u.err.Error() }
func (u *usageFault) Unwrap() error { return u.err }

func argsFault(cmd *cobra.Command, err error) error {
	if unknownCmd.MatchString(err.Error()) {
		return err
	}
	return &usageFault{cmd: cmd, kind: apitypes.MissArgs, err: err}
}

var (
	commandWord   = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)
	flagWord      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	unknownCmd    = regexp.MustCompile(`^unknown command "([^"]*)" for `)
	quotedName    = regexp.MustCompile(`"([^"]+)"`)
	flagGroup     = regexp.MustCompile(`flags in the group \[([^\]]*)\]`)
	shorthandName = regexp.MustCompile(`'(.)'`)
)

func groupArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	return errors.New("unknown command " + strconv.Quote(args[0]) + " for " + strconv.Quote(cmd.CommandPath()))
}

func helpWanted(args []string) bool {
	return args == nil || slices.Contains(args, "--help") || slices.Contains(args, "-h")
}

func argsTaken(kind apitypes.CLIMissKind, n int) int {
	if kind == apitypes.MissUnknownCommand && n > 0 {
		return n - 1
	}
	return n
}

func commandToken(word string) string {
	lowered := strings.ToLower(word)
	return lo.Ternary(commandWord.MatchString(lowered), lowered, "")
}

type missFlag struct {
	name       string
	known      bool
	takesValue bool
}

type missFlags struct {
	long  map[string]missFlag
	short map[string]missFlag
}

func longAsked(args []string) []string {
	return lo.FilterMap(args, func(a string, _ int) (string, bool) { return strings.CutPrefix(a, "--") })
}

func shortAsked(args []string) []string {
	return lo.Uniq(lo.FlatMap(args, func(a string, _ int) []string {
		if !shortFlags(a) {
			return nil
		}
		return lo.Times(len(a)-1, func(i int) string { return a[i+1 : i+2] })
	}))
}

func shortFlags(a string) bool { return strings.HasPrefix(a, "-") && len(a) > 1 }

func firstArg(flags missFlags, rest []string) string {
	for i := range rest {
		if argCount(flags, rest[:i+1]) == 1 {
			return rest[i]
		}
	}
	return ""
}

func classify(err error) (apitypes.CLIMissKind, string, *cobra.Command) {
	var uf *usageFault
	usage := errors.As(err, &uf)
	if usage && uf.kind == apitypes.MissArgs {
		return apitypes.MissArgs, "", uf.cmd
	}
	cmd := faultCommand(uf)
	var notExist *pflag.NotExistError
	var needsValue *pflag.ValueRequiredError
	var badValue *pflag.InvalidValueError
	var badSyntax *pflag.InvalidSyntaxError
	msg := err.Error()
	switch {
	case errors.As(err, &notExist):
		name := notExist.GetSpecifiedName()
		if notExist.GetSpecifiedShortnames() != "" {
			if m := shorthandName.FindStringSubmatch(msg); m != nil {
				return apitypes.MissUnknownFlag, flagToken(m[1], true), cmd
			}
			return apitypes.MissUnknownFlag, "", cmd
		}
		return apitypes.MissUnknownFlag, flagToken(name, false), cmd
	case errors.As(err, &needsValue) && needsValue.GetFlag() != nil:
		return apitypes.MissFlagValue, flagToken(needsValue.GetFlag().Name, false), cmd
	case errors.As(err, &badValue) && badValue.GetFlag() != nil:
		return apitypes.MissFlagValue, flagToken(badValue.GetFlag().Name, false), cmd
	case errors.As(err, &badSyntax):
		return apitypes.MissUnknownFlag, "", cmd
	case strings.HasPrefix(msg, "unknown flag: --"):
		return apitypes.MissUnknownFlag, flagToken(strings.TrimSpace(strings.TrimPrefix(firstLine(msg), "unknown flag: --")), false), cmd
	case strings.HasPrefix(msg, "unknown command "):
		if m := unknownCmd.FindStringSubmatch(msg); m != nil {
			if w := strings.ToLower(m[1]); commandWord.MatchString(w) {
				return apitypes.MissUnknownCommand, w, cmd
			}
		}
		return apitypes.MissUnknownCommand, "", cmd
	case strings.HasPrefix(msg, "required flag(s) "):
		return apitypes.MissMissingFlag, flagTokens(quotedName.FindAllStringSubmatch(msg, -1)), cmd
	case flagGroup.MatchString(msg):
		m := flagGroup.FindStringSubmatch(msg)
		names := strings.Fields(m[1])
		groups := lo.Map(names, func(n string, _ int) []string { return []string{"", n} })
		return apitypes.MissFlagGroup, flagTokens(groups), cmd
	}
	if uf != nil {
		return apitypes.MissFlagValue, "", cmd
	}
	return "", "", nil
}

func faultCommand(u *usageFault) *cobra.Command {
	if u == nil {
		return nil
	}
	return u.cmd
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func flagToken(name string, short bool) string {
	word := strings.ToLower(strings.TrimSpace(name))
	if !flagWord.MatchString(word) {
		return ""
	}
	if short {
		return "-" + word
	}
	return "--" + word
}

func flagTokens(matches [][]string) string {
	return strings.Join(lo.FilterMap(matches, func(m []string, _ int) (string, bool) {
		t := flagToken(m[1], false)
		return t, t != ""
	}), " ")
}

func commandPath(root, cmd *cobra.Command) string {
	return strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), root.Name()))
}

type cluster struct {
	names []string
	done  bool
}

func flagNames(flags missFlags, args []string) []string {
	end := slices.Index(args, "--")
	all := lo.FlatMap(args[:lo.Ternary(end < 0, len(args), end)], func(a string, _ int) []string { return namesIn(flags, a) })
	sorted := lo.Uniq(slices.Sorted(slices.Values(all)))
	return sorted[:min(len(sorted), 20)]
}

func namesIn(flags missFlags, a string) []string {
	switch {
	case strings.HasPrefix(a, "--"):
		name, _, _ := strings.Cut(a[2:], "=")
		return lo.Compact([]string{flagToken(name, false)})
	case shortFlags(a):
		short, _, _ := strings.Cut(a[1:], "=")
		return lo.Reduce([]rune(short), func(c cluster, r rune, _ int) cluster { return clustered(flags, c, string(r)) }, cluster{}).names
	}
	return nil
}

func clustered(flags missFlags, c cluster, letter string) cluster {
	if c.done {
		return c
	}
	if f := flags.short[letter]; f.known {
		return cluster{names: slices.Concat(c.names, []string{"--" + f.name}), done: f.takesValue}
	}
	if t := flagToken(letter, true); t != "" {
		return cluster{names: slices.Concat(c.names, []string{t}), done: true}
	}
	return c
}

type counted struct {
	n     int
	taken bool
	ended bool
}

func argCount(flags missFlags, rest []string) int {
	return lo.Reduce(rest, func(c counted, a string, i int) counted {
		switch {
		case c.ended:
			return c
		case c.taken:
			return counted{n: c.n}
		case a == "--":
			return counted{n: c.n + len(rest) - i - 1, ended: true}
		case shortFlags(a):
			return counted{n: c.n, taken: takesNext(flags, a)}
		}
		return counted{n: c.n + 1}
	}, counted{}).n
}

func takesNext(flags missFlags, a string) bool {
	if strings.Contains(a, "=") {
		return false
	}
	if name, long := strings.CutPrefix(a, "--"); long {
		return flags.long[name].takesValue
	}
	return flags.short[a[len(a)-1:]].takesValue
}

var knownAgents = []struct{ env, name string }{
	{"CLAUDECODE", "claude-code"},
	{"CODEX_SANDBOX", "codex"},
	{"CURSOR_AGENT", "cursor"},
	{"GEMINI_CLI", "gemini-cli"},
	{"OPENCODE", "opencode"},
}

var notAgentChar = regexp.MustCompile(`[^a-z0-9-]+`)

func agentOf(getenv func(string) string) string {
	if v := strings.Trim(notAgentChar.ReplaceAllString(strings.ToLower(strings.TrimSpace(getenv("WHISK_AGENT"))), "-"), "-"); v != "" {
		return shortAgent(v)
	}
	for _, a := range knownAgents {
		if on(getenv(a.env)) {
			return a.name
		}
	}
	return ""
}

func shortAgent(name string) string {
	if len(name) <= 32 {
		return name
	}
	return strings.TrimRight(name[:32], "-")
}

func reportsOff(getenv func(string) string) bool {
	return on(getenv("WHISK_NO_TELEMETRY")) || on(getenv("DO_NOT_TRACK"))
}

func on(v string) bool {
	word := strings.ToLower(strings.TrimSpace(v))
	return word != "" && word != "0" && word != "false"
}

func fromClient(m apitypes.CLIMiss, version, os, arch, agent string, terminal bool) apitypes.CLIMiss {
	return apitypes.CLIMiss{Kind: m.Kind, Command: m.Command, Word: m.Word, Flags: m.Flags, Args: m.Args,
		Version: version, OS: os, Arch: arch, Agent: agent, Terminal: terminal}
}

func missesSubcommand(runnable, hasSubcommands bool, word string) bool {
	return !runnable && hasSubcommands && namesSubcommand(word)
}

func namesSubcommand(word string) bool {
	return word != "" && word != "help"
}

func argsAfterWord(n int) int {
	return max(n-1, 0)
}

func missFlagOf(f *pflag.Flag) missFlag {
	if f == nil {
		return missFlag{}
	}
	return missFlag{name: f.Name, known: true, takesValue: f.NoOptDefVal == ""}
}
