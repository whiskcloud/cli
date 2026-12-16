package whisk

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/contract/endpoints"
)

const excludePath = ".git/info/exclude"

func excludeBinding(target string) error {
	existing, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(excludePath)))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	merged, changed := withExcluded(string(existing), "/"+config.BindingPath)
	if !changed {
		return nil
	}
	return safefile.Write(target, excludePath, []byte(merged), 0o644)
}

func withExcluded(existing, line string) (string, bool) {
	for _, l := range strings.Split(existing, "\n") {
		if strings.TrimSpace(l) == line {
			return existing, false
		}
	}
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		existing += "\n"
	}
	return existing + line + "\n", true
}

func emptyOrMissing(dir string) bool {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return true
	}
	return err == nil && len(entries) == 0
}

func gitOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Scheme + "://" + u.Host
}

func cloneConfig(origin, exe string, schannel bool) [][]string {
	out := gitcmd.HelperPlan(gitcmd.HelperKey(origin), nil, gitcmd.HelperValues(exe))
	if schannel {
		out = append(out, []string{"http.sslBackend", "schannel"})
	}
	return out
}

func cloneFailed(res gitcmd.Result, host, goos string, triedSchannel bool) error {
	tail := gitcmd.LastLines(res.Stderr, 10)
	details := map[string]any{"git": tail}
	switch gitcmd.Failure(res.Stderr, gitcmd.PushUnknown) {
	case "tls":
		e := tlsUntrusted(host, goos, triedSchannel, details)
		e.Fix = strings.ReplaceAll(e.Fix, "whisk deploy again", "whisk clone again")
		return e
	case "network":
		return output.New("PLATFORM_UNAVAILABLE", "git clone could not reach the platform: "+lastLine(tail), "Retry with backoff. Check WHISK_API if you meant another endpoint.", details)
	case "auth":
		return output.New("AUTH_REQUIRED", "The platform refused the token for git clone.", "Run whisk login again and approve the code for this app (or the whole org), then retry.", details)
	}
	if unpackFailed(res.Stderr) {
		return output.New("GIT_UNPACK_FAILED", "The platform sent the code, and git on this computer could not unpack it: "+lastLine(tail), unpackFix(goos), details)
	}
	return output.New("GIT_CLONE_FAILED", fmt.Sprintf("git clone failed (exit %d): %s", res.ExitCode, lastLine(tail)), "Read details.git for git's own words. Check git version is 2.30 or newer and the folder is writable, then run whisk clone again; if it fails the same way, send whisk feedback with the output.", details)
}

var unpackSigns = []string{
	"invalid index-pack output", "index-pack failed", "index-pack died", "unpack-objects failed",
	"unable to write", "no space left on device", "permission denied", "unable to create temporary file",
}

func unpackFailed(stderr string) bool {
	if gitcmd.Failure(stderr, gitcmd.PushUnknown) != "other" {
		return false
	}
	low := strings.ToLower(stderr)
	return slices.ContainsFunc(unpackSigns, func(sign string) bool { return strings.Contains(low, sign) })
}

func unpackFix(goos string) string {
	fix := "The platform's side worked; the fault is on this computer. Clone into a folder on a local disk with free space, outside any synced folder, then run whisk clone again."
	if goos == "windows" {
		fix = "The platform's side worked; the fault is on this computer. On Windows this is most often antivirus or a synced folder (OneDrive) holding git's files while it unpacks: clone into a local folder outside OneDrive, such as C:\\src, or exclude that folder from real-time scanning, update Git for Windows, then run whisk clone again."
	}
	return fix
}

func cloneRetry(stderr string) ([]string, string) {
	switch {
	case gitcmd.Failure(stderr, gitcmd.PushUnknown) == "network":
		return []string{}, "The connection to the git host dropped part-way."
	case unpackFailed(stderr):
		return []string{"-c", "pack.threads=1"}, "git on this computer could not unpack the copy the platform sent."
	}
	return nil, ""
}

func (s *session) gitSecret(client *api.Client, cred config.Credential) (string, error) {
	if client.Key == nil {
		return cred.Token, nil
	}
	pw, err := api.Call(s.ctx, client, endpoints.GitPassword)
	if err != nil {
		return "", wrap(err)
	}
	return pw.Password, nil
}

func credentialRefusal(err error) string {
	var e *output.Error
	if !errors.As(err, &e) {
		e = &output.Error{Code: "AUTH_REQUIRED", Message: err.Error(), Fix: "Run whisk login, then run the git command again."}
	}
	out := "whisk: " + e.Code + ": " + gitLine(e.Message) + "\n"
	if e.Fix != "" {
		out += "whisk: fix: " + gitLine(e.Fix) + "\n"
	}
	return out
}

func gitLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func parseCredentialRequest(r io.Reader) map[string]string {
	req := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			req[k] = v
		}
	}
	return req
}

func credentialForUs(req map[string]string) bool {
	return req["protocol"] == "" || req["protocol"] == "https"
}

func credentialAnswer(req map[string]string, token string) string {
	if !credentialForUs(req) {
		return ""
	}
	return "username=whisk\npassword=" + token + "\n"
}

func cloneCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "clone <org>/<app> [directory]",
		Short: "Copy an app's code from Whisk into a new directory, ready for git pull and whisk deploy",
		Long: `Clones the app's repository into the directory (default: the app's slug) with the remote named
"whisk", binds the directory to the app, and makes plain git pull, fetch and push work there by
pointing git's credential helper for the git host at whisk git-credential. The token stays in the
credential store; nothing secret is written to .git/config.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: run,
	}
}

func gitCredentialCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:    "git-credential <get|store|erase>",
		Short:  "Answer git's credential requests for the Whisk git host with the stored token",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE:   run,
	}
}

func cloneRef(args []string) (string, string, string, *output.Error) {
	org, app, err := config.ParseRef(args[0])
	if err != nil {
		return "", "", "", output.New("INVALID_REQUEST", err.Error(), "Pass <org>/<app>, for example acme/crm.", nil)
	}
	return org, app, lo.TernaryF(len(args) == 2, func() string { return args[1] }, func() string { return app }), nil
}

func repoMissing(gitURL, org, app string) *output.Error {
	if gitURL != "" {
		return nil
	}
	return output.New("PLATFORM_UNAVAILABLE", fmt.Sprintf("The platform returned no repository URL for %s/%s.", org, app), "The app's repository is not ready yet; retry in a moment. whisk apps info shows git_url once it exists.", nil)
}

func cloneTarget(workDir, dir string) string {
	return lo.Ternary(filepath.IsAbs(dir), dir, filepath.Join(workDir, dir))
}

func dirInUse(free bool, dir, org, app string) *output.Error {
	if free {
		return nil
	}
	return output.New("INVALID_REQUEST", fmt.Sprintf("%s already exists and is not empty.", dir), "Pass a directory that does not exist yet, for example whisk clone "+org+"/"+app+" "+app+"-2.", map[string]any{"dir": dir})
}

func credentialsRefused(err error, gitURL string) error {
	return output.New("PLATFORM_UNAVAILABLE", err.Error()+".", "Check WHISK_API points at the Whisk platform you meant, then retry.", map[string]any{"git_url": gitURL})
}

func bindClonePlan(alreadyBound, fork bool) (bool, bool) {
	return !alreadyBound, !alreadyBound && fork
}

func headSha(res gitcmd.Result, err error) string {
	return lo.Ternary(err == nil && res.OK(), res.Out(), "")
}

func cloneSummary(org, app, dir, sha string) string {
	if sha == "" {
		return fmt.Sprintf("Cloned %s/%s into %s. The app has no code yet; add some and run whisk deploy.", org, app, dir)
	}
	return fmt.Sprintf("Cloned %s/%s into %s at %s. git pull and git push work there; whisk deploy puts changes live.", org, app, dir, short(sha))
}

type cloneState struct {
	Schannel bool
	Retried  bool
}

type cloneAction struct {
	Again bool
	Extra []string
	Say   string
}

func nextCloneStep(res gitcmd.Result, goos, host string, st cloneState) (cloneState, cloneAction) {
	extra, why := cloneRetry(res.Stderr)
	switch {
	case res.OK():
		return st, cloneAction{}
	case !st.Schannel && !st.Retried && goos == "windows" && gitcmd.Failure(res.Stderr, gitcmd.PushUnknown) == "tls":
		return cloneState{Schannel: true}, cloneAction{Again: true, Say: fmt.Sprintf("git's OpenSSL does not trust %s; retrying with the Windows certificate store.", host)}
	case !st.Retried && extra != nil:
		return cloneState{Schannel: st.Schannel, Retried: true}, cloneAction{Again: true, Extra: extra, Say: why + " Retrying once."}
	}
	return st, cloneAction{}
}

func cloneArgs(st cloneState, act cloneAction, args []string) []string {
	return slices.Concat(lo.Ternary(st.Schannel, gitcmd.SchannelArgs, nil), act.Extra, args)
}

func localConfigArgs(c []string) []string {
	return slices.Concat([]string{"config", "--local"}, c)
}
