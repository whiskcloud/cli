//purity:shell

package whisk

import (
	"net/url"
	"slices"
	"strings"

	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/contract/over"
)

type signingIn struct {
	origin string
	key    string
	exe    string
	plan   [][]string
}

type helping struct {
	at     int
	failed bool
}

func (s *session) setupGitHelper(gitURL string) {
	wanted := helperWanted(s.env.SetupGit, gitURL)
	if !wanted {
		return
	}
	h, ok := s.helperToConfigure(gitURL)
	if !ok {
		return
	}
	s.configureHelper(h)
}

func (s *session) helperToConfigure(gitURL string) (signingIn, bool) {
	origin, ours := helperOrigin(gitURL)
	if !ours {
		return signingIn{}, false
	}
	exe, err := s.executable()
	if err != nil {
		return signingIn{}, false
	}
	key := gitcmd.HelperKey(origin)
	cur, err := s.git.Run(s.ctx, s.env.Dir, nil, "config", "--global", "--get-all", key)
	readable := configReadable(cur, err)
	if !readable {
		return signingIn{}, false
	}
	plan := gitcmd.HelperPlan(key, helperValuesIn(cur), gitcmd.HelperValues(exe))
	return signingIn{origin: origin, key: key, exe: exe, plan: plan}, true
}

func (s *session) configureHelper(h signingIn) {
	more := func(p helping) bool { return !p.failed && p.at < len(h.plan) }
	end := over.While(helping{}, more, func(p helping) helping { return s.configureHelperStep(h, p.at) })
	if helperChanged(end.failed, len(h.plan)) {
		s.printer.Progress("git now signs in to %s with your Whisk login, so git push and pull there never ask for a password.", h.origin)
	}
}

func (s *session) configureHelperStep(h signingIn, at int) helping {
	res, err := s.git.Run(s.ctx, s.env.Dir, nil, slices.Concat([]string{"config", "--global"}, h.plan[at])...)
	if !gitSucceeded(res, err) {
		s.printer.Progress("Could not make whisk git's sign-in for %s in your global git config (%s), so plain git commands there may ask for a password; whisk deploy is not affected. Run: git config --global --add %s %q",
			h.origin, lastLine(gitcmd.LastLines(res.Stderr, 1)), h.key, gitcmd.HelperValues(h.exe)[1])
		return helping{at: at, failed: true}
	}
	return helping{at: at + 1}
}

func helperOrigin(gitURL string) (string, bool) {
	origin, err := gitcmd.CredentialOrigin(gitURL)
	return origin, err == nil && strings.HasPrefix(origin, "https://")
}

func gitURLOf(api string) string {
	u, err := url.Parse(api)
	return gitURLAt(u, err)
}
