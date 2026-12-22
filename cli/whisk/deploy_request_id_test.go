package whisk

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

func TestPushFailedClasses(t *testing.T) {
	gitURL := "https://git.whisk.run/01J/a1.git"
	for _, c := range []struct {
		name    string
		stderr  string
		outcome gitcmd.PushOutcome
		goos    string
		retried bool
		took    time.Duration
		code    string
		exit    int
		message string
	}{
		{"a 503 is the platform being unavailable", "fatal: unable to access 'https://git.whisk.run/01J/a1.git/': The requested URL returned error: 503\n", 0, "linux", false, time.Second, "PLATFORM_UNAVAILABLE", 5,
			"git push could not reach the platform: fatal: unable to access 'https://git.whisk.run/01J/a1.git/': The requested URL returned error: 503"},
		{"a long push that dropped", "fatal: the remote end hung up unexpectedly\n", 0, "linux", false, 5 * time.Minute, "PLATFORM_UNAVAILABLE", 5,
			"git push lost its connection after 5 minutes of uploading: fatal: the remote end hung up unexpectedly"},
		{"an untrusted certificate", "fatal: unable to access: SSL certificate problem: unable to get local issuer certificate\n", 0, "linux", false, time.Second, "GIT_TLS_UNTRUSTED", 0,
			"git does not trust the certificate of git.whisk.run."},
		{"an untrusted certificate on Windows after schannel", "SSL certificate problem\n", 0, "windows", true, time.Second, "GIT_TLS_UNTRUSTED", 0,
			"Neither git's OpenSSL nor the Windows certificate store trusts the certificate of git.whisk.run."},
		{"a refused token", "remote: Authentication failed\n", 0, "linux", false, time.Second, "AUTH_REQUIRED", 0,
			"The platform refused the token for git push."},
		{"a rejected push", "remote: no\n", gitcmd.PushRejected, "linux", false, time.Second, "INVALID_REQUEST", 3,
			"The platform rejected the push: pre-receive hook declined."},
	} {
		details := map[string]any{"git": []string{"x"}, "summary": "pre-receive hook declined"}
		err := pushFailed(gitcmd.Result{ExitCode: 128, Stderr: c.stderr}, c.outcome, "pre-receive hook declined", []string{strings.TrimSpace(c.stderr)}, details, gitHost(gitURL), c.goos, c.retried, c.took)
		var e *output.Error
		if !errors.As(err, &e) || e.Code != c.code || e.Message != c.message || (c.exit != 0 && output.ExitCode(e) != c.exit) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	other := pushFailed(gitcmd.Result{ExitCode: 1, Stderr: "boom\n"}, 0, "", []string{"boom"}, map[string]any{}, gitHost(gitURL), "linux", false, time.Second)
	var oe *output.Error
	if errors.As(other, &oe) || other.Error() != "git push failed (exit 1): boom" {
		t.Errorf("another failure: %v", other)
	}
}

func TestWithRequestID(t *testing.T) {
	plain := errors.New("git push failed (exit 1): boom")
	if got := withRequestID(plain, ""); got.Error() != plain.Error() || !errors.Is(got, plain) {
		t.Errorf("no ID: %v", got)
	}
	if got := withRequestID(plain, "01M5"); got.Error() != "git push failed (exit 1): boom (request 01M5)" || !errors.Is(got, plain) {
		t.Errorf("a plain error: %v", got)
	}
	for _, c := range []struct {
		name    string
		message string
		details map[string]any
		want    string
	}{
		{"a message ending in a full stop", "git push could not reach the platform: 503.", map[string]any{"git": "x"}, "git push could not reach the platform: 503. Request ID: 01M5."},
		{"a message without one", "git push could not reach the platform: 503", nil, "git push could not reach the platform: 503. Request ID: 01M5."},
		{"padding is trimmed", "  rejected \n", map[string]any{}, "rejected. Request ID: 01M5."},
	} {
		in := &output.Error{Code: "PLATFORM_UNAVAILABLE", Message: c.message, Fix: "retry", Docs: "d", Details: c.details, Status: 503, Exit: 5}
		got := withRequestID(in, "01M5")
		var e *output.Error
		if !errors.As(got, &e) || e.Message != c.want || e.Details["request_id"] != "01M5" || e.Code != "PLATFORM_UNAVAILABLE" || e.Fix != "retry" || e.Docs != "d" || e.Status != 503 || e.Exit != 5 {
			t.Errorf("%s: %+v", c.name, got)
		}
		if in.Message != c.message || in.Details["request_id"] != nil {
			t.Errorf("%s: the original was changed: %+v", c.name, in)
		}
		if c.details != nil && e.Details["git"] != c.details["git"] {
			t.Errorf("%s: details lost: %v", c.name, e.Details)
		}
	}
	if joined := strings.Join(gitcmd.TraceEnv("/tmp/t"), " "); !strings.Contains(joined, "GIT_TRACE_CURL_NO_DATA=1") || !strings.Contains(joined, "GIT_TRACE_REDACT=1") || !strings.Contains(joined, "GIT_TRACE_CURL=/tmp/t") {
		t.Errorf("the trace must carry headers only, redacted: %s", joined)
	}
}
