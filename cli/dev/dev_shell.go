//purity:shell

package dev

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/cli/scaffold"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/stub"
)

func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func freePorts(n int) ([]int, error) {
	taken := n <= 0
	if taken {
		return []int{}, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer l.Close()
	rest, err := freePorts(n - 1)
	if err != nil {
		return nil, err
	}
	return slices.Concat([]int{l.Addr().(*net.TCPAddr).Port}, rest), nil
}

func DockerDesktop(ctx context.Context) bool {
	out, err := run.Command(ctx, dockerQuick, "docker", "info", "--format", "{{.OperatingSystem}}").Output()
	return err == nil && strings.Contains(string(out), "Docker Desktop")
}

func CheckDocker(ctx context.Context) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("docker is not installed or not on PATH; whisk dev needs Docker with the compose plugin")
	}
	if err := run.Command(ctx, dockerQuick, "docker", "compose", "version").Run(); err != nil {
		return errors.New("docker compose does not answer; install the compose plugin or start Docker")
	}
	return nil
}

func Up(ctx context.Context, o Options, log io.Writer) (Stack, error) {
	stack, err := writeStack(ctx, o)
	if err != nil {
		return Stack{}, err
	}
	if err := ignoreDevFiles(o.AppDir, log); err != nil {
		return Stack{}, err
	}
	seedSecrets(filepath.Join(filepath.Dir(stack.File), "secrets.env"), o.Manifest.Secrets)
	project := "whisk-" + o.Manifest.Name
	fmt.Fprintf(log, "dev: starting %s (postgres, pgbouncer, inngest%s%s)\n", project, when(o.Manifest.KV, ", valkey"), when(o.Manifest.Storage, ", storage"))
	if err := composeStart(ctx, o.AppDir, stack.File, project); err != nil {
		return Stack{}, err
	}
	if err := waitTCP(ctx, stack.Ports.PgBouncer, 60*time.Second); err != nil {
		return Stack{}, fmt.Errorf("pgbouncer did not answer on port %d: %v", stack.Ports.PgBouncer, err)
	}
	return stack, nil
}

func writeStack(ctx context.Context, o Options) (Stack, error) {
	dir, err := safefile.Inside(o.AppDir, Dir)
	if err != nil {
		return Stack{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Stack{}, err
	}
	file := filepath.Join(dir, "compose.yaml")
	internal := o.Port + 2
	hostNet := runtime.GOOS == "linux" && !DockerDesktop(ctx)
	running, reuse := runningPorts(ctx, file, "whisk-"+o.Manifest.Name, o.Manifest, internal, hostNet)
	ports, portsErr := chosenPorts(o.Manifest, running, reuse)
	if portsErr != nil {
		return Stack{}, portsErr
	}
	plan := BuildPlan(o.Manifest, ports, internal, hostNet)
	if !reuse {
		if err := safefile.WriteFile(file, []byte(plan.Compose), 0o644); err != nil {
			return Stack{}, err
		}
	}
	return Stack{Plan: plan, Ports: ports, File: file}, nil
}

func chosenPorts(m manifest.Manifest, running Ports, reuse bool) (Ports, error) {
	if reuse {
		return running, nil
	}
	got, err := freePorts(6)
	if err != nil {
		return Ports{}, err
	}
	return usedPorts(m, Ports{Postgres: got[0], PgBouncer: got[1], Inngest: got[2], Valkey: got[3], Storage: got[4], Console: got[5]}), nil
}

func ignoreDevFiles(appDir string, log io.Writer) error {
	added, err := EnsureIgnored(appDir)
	if err != nil {
		return err
	}
	changed := len(added) > 0
	if changed {
		fmt.Fprintf(log, "dev: added %s to .gitignore\n", strings.Join(added, ", "))
	}
	return nil
}

func seedSecrets(path string, names []string) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		_ = safefile.WriteFile(path, []byte(secretsTemplate(names)), 0o600)
	}
}

func composeStart(ctx context.Context, appDir, file, project string) error {
	cmd := run.Command(ctx, composeUp, "docker", "compose", "-f", file, "-p", project, "up", "-d", "--wait", "--quiet-pull")
	cmd.Dir = appDir
	var errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.Discard, &errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker compose up: %v\n%s", err, strings.TrimSpace(errOut.String()))
	}
	return nil
}

func runningPorts(ctx context.Context, file, project string, m manifest.Manifest, internal int, hostNet bool) (Ports, bool) {
	src, err := os.ReadFile(file)
	if err != nil {
		return Ports{}, false
	}
	ports, ok := reusable(string(src), m, internal, hostNet)
	if !ok {
		return Ports{}, false
	}
	out, psErr := run.Command(ctx, dockerQuick, "docker", "compose", "-f", file, "-p", project, "ps", "--format", "json", "--status", "running").Output()
	if psErr != nil {
		return Ports{}, false
	}
	idle := len(bytes.TrimSpace(out)) == 0
	if idle {
		return Ports{}, false
	}
	return ports, true
}

func waitTCP(ctx context.Context, port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		late := !time.Now().Before(deadline)
		if late {
			return errors.New("timeout")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			c.Close()
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func Down(ctx context.Context, appDir string, m manifest.Manifest, wipe bool, log io.Writer) error {
	file := filepath.Join(appDir, filepath.FromSlash(Dir), "compose.yaml")
	if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(log, "dev: nothing to stop; no .whisk/dev/compose.yaml")
		return nil
	}
	tmp, err := os.MkdirTemp("", "whisk-dev-down-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	own := filepath.Join(tmp, "compose.yaml")
	if err := os.WriteFile(own, []byte(DownPlan(m).Compose), 0o600); err != nil {
		return err
	}
	cmd := run.Command(ctx, composeDown, "docker", downArgs(own, m.Name, wipe)...)
	cmd.Dir = tmp
	cmd.Stdout, cmd.Stderr = log, log
	return cmd.Run()
}

func EnsureIgnored(appDir string) ([]string, error) {
	path, err := safefile.Inside(appDir, ".gitignore")
	if err != nil {
		return nil, err
	}
	existing, readErr := os.ReadFile(path)
	broken := unreadable(readErr)
	if broken {
		return nil, readErr
	}
	merged, added := scaffold.MergeGitignore(string(existing))
	complete := len(added) == 0
	if complete {
		return nil, nil
	}
	return added, safefile.WriteFile(path, []byte(merged), 0o644)
}

func RunStub(ctx context.Context, o Options, s Stack, appCmd []string) error {
	opts := stub.Options{
		ManifestPath: filepath.Join(o.AppDir, "whisk.yaml"),
		Listen:       fmt.Sprintf("127.0.0.1:%d", o.Port),
		API:          fmt.Sprintf("127.0.0.1:%d", o.Port+1),
		Internal:     fmt.Sprintf("127.0.0.1:%d", o.Port+2),
		As:           o.Identity.As,
		Name:         o.Identity.Name,
		Groups:       o.Identity.Groups,
		Roles:        o.Identity.Roles,
		Audience:     o.Identity.Audience,
		DatabaseURL:  s.Plan.DatabaseURL,
		DirectURL:    s.Plan.DirectURL,
		SecretsFile:  filepath.Join(o.AppDir, filepath.FromSlash(Dir), "secrets.env"),
		InngestURL:   s.Plan.InngestURL,
		ExtraEnv:     slices.Concat(s.Plan.ExtraEnv, o.Env),
		Flags:        o.Flags,
		Migrate:      true,
		Log:          o.Log,
	}
	return stub.Run(ctx, opts, appCmd)
}
