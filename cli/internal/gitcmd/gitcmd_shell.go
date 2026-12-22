//purity:shell

package gitcmd

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"slices"

	"github.com/whisk-run/contract/run"
)

func (Exec) Run(ctx context.Context, dir string, env []string, args ...string) (Result, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return Result{}, ErrNotInstalled
	}
	cmd := run.Command(ctx, Timeout, "git", args...)
	cmd.Dir = dir
	cmd.Env = slices.Concat(os.Environ(), env)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var exit *exec.ExitError
	exited := errors.As(err, &exit)
	if exited {
		return Result{Stdout: out.String(), Stderr: errb.String(), ExitCode: failedExit(exit.ExitCode())}, nil
	}
	return Result{Stdout: out.String(), Stderr: errb.String()}, err
}

func Credential(token, gitURL string) ([]string, []string, error) {
	origin, err := CredentialOrigin(gitURL)
	if err != nil {
		return nil, nil, err
	}
	env, args := credentialFor(token, origin)
	return env, args, nil
}

func CredentialOrigin(gitURL string) (string, error) {
	u, err := url.Parse(gitURL)
	return originOf(gitURL, u, err)
}

func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}
