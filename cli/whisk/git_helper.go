package whisk

import (
	"net/url"
	"strings"

	"github.com/whisk-run/cli/internal/gitcmd"
)

func configReadable(cur gitcmd.Result, err error) bool {
	return err == nil && (cur.OK() || cur.ExitCode == 1)
}

func helperValuesIn(cur gitcmd.Result) []string {
	if !cur.OK() {
		return nil
	}
	return gitcmd.ConfigValues(cur.Stdout)
}

func gitURLAt(u *url.URL, err error) string {
	if err != nil || u.Scheme != "https" || u.Port() != "" {
		return ""
	}
	rest, ok := strings.CutPrefix(u.Hostname(), "api.")
	if !ok || rest == "" {
		return ""
	}
	return "https://git." + rest
}

func helperWanted(setUp bool, gitURL string) bool {
	return setUp && gitURL != ""
}

func repoints(verified bool, gitURL string) bool { return verified && gitURL != "" }

func helperChanged(failed bool, steps int) bool {
	return !failed && steps > 0
}

func helperGoesOn(failed bool, at, steps int) bool { return !failed && at < steps }

func remoteOutdated(cur gitcmd.Result, gitURL string) bool {
	return cur.OK() && gitcmd.RemoteDisagrees(cur.Out(), gitURL)
}

func gitFault(what string, res gitcmd.Result, err error) error {
	if err != nil {
		return err
	}
	if !res.OK() {
		return gitFailed(what, res)
	}
	return nil
}

func helperOrigin(gitURL string) (string, bool) {
	origin, err := gitcmd.CredentialOrigin(gitURL)
	return origin, err == nil && strings.HasPrefix(origin, "https://")
}
