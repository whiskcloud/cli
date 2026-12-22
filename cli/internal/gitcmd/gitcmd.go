package gitcmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/over"

	werrors "github.com/whisk-run/contract/errors"
)

type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

func (r Result) OK() bool { return r.ExitCode == 0 }

func (r Result) Out() string { return strings.TrimSpace(r.Stdout) }

type Runner interface {
	Run(ctx context.Context, dir string, env []string, args ...string) (Result, error)
}

var ErrNotInstalled = errors.New("git is not installed or not on PATH")

const Timeout = 30 * time.Minute

type Exec struct{}

const TokenVar = "WHISK_GIT_TOKEN"

func HelperKey(origin string) string { return "credential." + origin + ".helper" }

func HelperValues(exe string) []string {
	return []string{"", `!"` + filepath.ToSlash(exe) + `" git-credential`}
}

func HelperPlan(key string, current, want []string) [][]string {
	if slices.Equal(current, want) {
		return nil
	}
	return slices.Concat(unsetAll(key, current), slices.Collect(func(yield func([]string) bool) {
		for _, v := range want {
			if !yield([]string{"--add", key, v}) {
				return
			}
		}
	}))
}

func unsetAll(key string, current []string) [][]string {
	if len(current) == 0 {
		return nil
	}
	return [][]string{{"--unset-all", key}}
}

func ConfigValues(stdout string) []string {
	trimmed := strings.TrimSuffix(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n")
	if stdout == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

var reHost = regexp.MustCompile(`^(([A-Za-z0-9-]+\.)*[A-Za-z0-9-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]+)?$`)

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

var SchannelArgs = []string{"-c", "http.sslBackend=schannel"}

var StallArgs = []string{"-c", "http.version=HTTP/1.1", "-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=60"}

func Networked(credential []string, command ...string) []string {
	return slices.Concat(credential, StallArgs, command)
}

type Sideband struct {
	DeployID string
	Error    *werrors.Detail
	Lines    []string
}

var (
	reAnsi   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	reCoded  = regexp.MustCompile(`^([A-Z][A-Z0-9_]+): (.*)$`)
	reDeploy = regexp.MustCompile(`^deploy ([A-Za-z0-9_-]+)$`)
)

func failedExit(code int) int {
	if code == 0 {
		return 1
	}
	return code
}

func credentialFor(token, origin string) ([]string, []string) {
	return []string{TokenVar + "=" + token, "GIT_TERMINAL_PROMPT=0"}, []string{
		"-c", "credential.helper=",
		"-c", "credential." + origin + `.helper=!f() { echo username=whisk; echo "password=$` + TokenVar + `"; }; f`,
	}
}

func originOf(gitURL string, u *url.URL, parseErr error) (string, error) {
	if parseErr != nil || !reHost.MatchString(u.Host) || u.User != nil {
		return "", fmt.Errorf("the platform gave a git address that is not a plain https URL: %q", gitURL)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && loopback(u.Hostname()):
	default:
		return "", fmt.Errorf("refusing to send the token to %s: the platform's git address must use https", u.Scheme+"://"+u.Host)
	}
	return u.Scheme + "://" + u.Host, nil
}

func stripAnsi(s string) string {
	return over.While(s,
		func(s string) bool { return reAnsi.ReplaceAllString(s, "") != s },
		func(s string) string { return reAnsi.ReplaceAllString(s, "") })
}

func sidebandPayload(raw string) string {
	line := strings.TrimSpace(stripAnsi(raw))
	payload, ok := strings.CutPrefix(strings.TrimSpace(strings.TrimPrefix(line, "remote: ")), "whisk:")
	if !ok {
		return ""
	}
	return strings.TrimSpace(payload)
}

func sentError(payload string) (werrors.Detail, bool) {
	if !strings.HasPrefix(payload, "{") {
		return werrors.Detail{}, false
	}
	var body werrors.Body
	err := json.Unmarshal([]byte(payload), &body)
	return body.Error, err == nil && body.Error.Code != ""
}

func codedError(payload string) (werrors.Detail, bool) {
	m := reCoded.FindStringSubmatch(payload)
	if m == nil || reDeploy.MatchString(payload) {
		return werrors.Detail{}, false
	}
	return werrors.Detail{Code: m[1], Message: m[2], Docs: werrors.DocsBase + m[1]}, true
}

func afterPrefix(lines []string, prefix string) string {
	line, _ := lo.Find(lines, func(l string) bool { return strings.HasPrefix(l, prefix) })
	return strings.TrimPrefix(line, prefix)
}

func errorStart(lines []string) int {
	if _, at, ok := lo.FindLastIndexOf(lines, func(l string) bool { _, ok := sentError(l); return ok }); ok {
		return at
	}
	return slices.IndexFunc(lines, func(l string) bool { _, ok := codedError(l); return ok })
}

func errorOn(line string) werrors.Detail {
	if sent, ok := sentError(line); ok {
		return sent
	}
	coded, _ := codedError(line)
	return coded
}

func sidebandError(lines []string) *werrors.Detail {
	at := errorStart(lines)
	if at < 0 {
		return nil
	}
	found := errorOn(lines[at])
	rest := lines[at+1:]
	return &werrors.Detail{Code: found.Code, Message: found.Message, Details: found.Details,
		Fix:  cmp.Or(found.Fix, afterPrefix(rest, "fix: ")),
		Docs: cmp.Or(found.Docs, afterPrefix(rest, "docs: "))}
}

func pushSummary(parts []string) string {
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[2])
}

func deployID(lines []string) string {
	line, _, ok := lo.FindLastIndexOf(lines, reDeploy.MatchString)
	if !ok {
		return ""
	}
	return reDeploy.FindStringSubmatch(line)[1]
}

func ParseSideband(stderr string) Sideband {
	raws := strings.FieldsFunc(stderr, func(r rune) bool { return r == '\n' || r == '\r' })
	lines := over.Keep(over.Map(raws, sidebandPayload), func(p string) bool { return p != "" })
	return Sideband{Lines: lines, DeployID: deployID(lines), Error: sidebandError(lines)}
}

func pushLine(line string) (PushOutcome, string, bool) {
	parts := strings.Split(strings.TrimRight(line, "\r"), "\t")
	if len(parts) < 2 || len(parts[0]) != 1 {
		return PushUnknown, "", false
	}
	switch parts[0] {
	case "=":
		return PushUpToDate, pushSummary(parts), true
	case "!":
		return PushRejected, pushSummary(parts), true
	case " ", "+", "*", "-":
		return PushUpdated, pushSummary(parts), true
	}
	return PushUnknown, "", false
}

type PushOutcome int

const (
	PushUnknown PushOutcome = iota
	PushUpdated
	PushUpToDate
	PushRejected
)

func ParsePush(stdout string) (PushOutcome, string) {
	for _, line := range strings.Split(stdout, "\n") {
		if outcome, summary, ok := pushLine(line); ok {
			return outcome, summary
		}
	}
	if strings.Contains(stdout, "Everything up-to-date") {
		return PushUpToDate, "up to date"
	}
	return PushUnknown, ""
}

func Behind(summary string) bool {
	return strings.HasPrefix(summary, "[rejected]") &&
		(strings.Contains(summary, "fetch first") || strings.Contains(summary, "non-fast-forward"))
}

func ParseStatus(stdout string) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, raw := range strings.Split(stdout, "\n") {
			line := strings.TrimRight(raw, "\r")
			if len(line) >= 4 && !yield(strings.TrimSpace(line[3:])) {
				return
			}
		}
	})
}

var reRefused = regexp.MustCompile(`unable to access .*returned error: 4(0[02-79]|[13-9][0-9]|2[0-8])\b`)

func Refusal(stderr string) string {
	said := slices.Collect(func(yield func(string) bool) {
		for _, l := range strings.Split(stderr, "\n") {
			line, remote := strings.CutPrefix(strings.TrimSpace(l), "remote:")
			if text := strings.TrimSpace(line); remote && text != "" && !yield(text) {
				return
			}
		}
	})
	return strings.Join(said, " ")
}

func Failure(stderr string, outcome PushOutcome) (kind string) {
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "ssl certificate problem"), strings.Contains(low, "unable to get local issuer certificate"),
		strings.Contains(low, "server certificate verification failed"), strings.Contains(low, "certificate verify failed"):
		return "tls"
	case reRefused.MatchString(low):
		return "refused"
	case strings.Contains(low, "could not resolve host"), strings.Contains(low, "failed to connect"),
		strings.Contains(low, "connection refused"), strings.Contains(low, "connection reset"),
		strings.Contains(low, "timed out"), strings.Contains(low, "unable to access"):
		return "network"
	case strings.Contains(low, "authentication failed"), strings.Contains(low, "403"),
		strings.Contains(low, "401"), strings.Contains(low, "invalid username or password"),
		strings.Contains(low, "could not read username"):
		return "auth"
	case outcome == PushRejected, strings.Contains(low, "[remote rejected]"), strings.Contains(low, "[rejected]"):
		return "rejected"
	case strings.Contains(low, "the remote end hung up"), strings.Contains(low, "unexpected disconnect"),
		strings.Contains(low, "early eof"), strings.Contains(low, "empty reply from server"),
		strings.Contains(low, "operation too slow"):
		return "network"
	}
	return "other"
}

func LastLines(text string, n int) []string {
	kept := slices.Collect(func(yield func(string) bool) {
		for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			if strings.TrimSpace(l) != "" && !yield(strings.TrimRight(l, "\r")) {
				return
			}
		}
	})
	return kept[max(0, len(kept)-n):]
}

func TraceEnv(path string) []string {
	return []string{"GIT_TRACE_CURL=" + path, "GIT_TRACE_CURL_NO_DATA=1", "GIT_TRACE_REDACT=1"}
}

var reRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func RequestID(trace string) string {
	ids := slices.Collect(func(yield func(string) bool) {
		for _, line := range strings.Split(trace, "\n") {
			_, header, received := strings.Cut(line, "<= Recv header:")
			name, raw, named := strings.Cut(header, ":")
			value := strings.TrimSpace(raw)
			if received && named && strings.EqualFold(strings.TrimSpace(name), "X-Whisk-Request-Id") && reRequestID.MatchString(value) && !yield(value) {
				return
			}
		}
	})
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}
