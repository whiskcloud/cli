package whisk

import (
	"errors"
	"slices"
	"strings"

	"github.com/samber/lo"
)

type elsewhereFault struct {
	err  error
	hint string
}

func (e *elsewhereFault) Error() string { return e.err.Error() }
func (e *elsewhereFault) Unwrap() error { return e.err }

var toolsOfTheirOwn = map[string]string{
	"whisk git": "git is its own program. In the app's folder run git push whisk main to deploy and git pull whisk main for its latest code; whisk clone <org>/<app> fetches an app's code for the first time.",
}

func elsewhereHint(word, here string, paths []string) string {
	typed := here + " " + word
	found := slices.Sorted(slices.Values(lo.Filter(paths, func(p string, _ int) bool {
		f := strings.Fields(p)
		return len(f) > 1 && strings.EqualFold(f[len(f)-1], word) && p != typed
	})))
	if word == "" || len(found) == 0 {
		return toolsOfTheirOwn[typed]
	}
	return "There is no " + typed + ". Run " + strings.Join(found, " or ") + "; add --help to see what it takes."
}

func unknownWord(here string, args []string, paths []string) error {
	if len(args) == 0 {
		return nil
	}
	err := errors.New("unknown command " + quote(args[0]) + " for " + quote(here))
	return &elsewhereFault{err: err, hint: elsewhereHint(args[0], here, paths)}
}

func quote(s string) string {
	return `"` + s + `"`
}

func elsewhereOf(err error) string {
	var e *elsewhereFault
	if !errors.As(err, &e) {
		return ""
	}
	return e.hint
}

type commandAlias struct {
	Path    []string
	Aliases []string
}

var wordsAgentsReachFor = map[string][]string{
	"db query": {"sql"}, "doctor": {"check"}, "envs": {"environments"}, "credentials": {"rotations"}, "status": {"ps", "metrics"},
}

func aliasesFor(paths []string) []commandAlias {
	return lo.FilterMap(paths, func(p string, _ int) (commandAlias, bool) {
		f := strings.Fields(p)
		aliases, ok := wordsAgentsReachFor[strings.Join(f[1:], " ")]
		return commandAlias{Path: f[1:], Aliases: aliases}, ok && len(f) > 1
	})
}
