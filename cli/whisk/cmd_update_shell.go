//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/run"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/release"
	"github.com/whisk-run/contract/run/runhttp"
)

func updateCmd(s *session) *cobra.Command {
	c := selfUpdateCommand(func(cmd *cobra.Command, args []string) error {
		check, _ := cmd.Flags().GetBool("check")
		force, _ := cmd.Flags().GetBool("force")
		return s.selfUpdate(check, force)
	})
	return withUpdateFlags(c)
}

func withUpdateFlags(c *cobra.Command) *cobra.Command {
	c.Flags().Bool("check", false, "report whether an update exists without installing it")
	c.Flags().Bool("force", false, "reinstall even when the versions match, or go back to an older release")
	return c
}

func (s *session) selfUpdate(check, force bool) error {
	base := s.releaseBase()
	text, err := s.fetchText(base + "/VERSION")
	if err != nil {
		return err
	}
	served := strings.TrimSpace(text)
	exe, err := s.executable()
	if err != nil {
		return err
	}
	signature := signatureState()
	result := updateResult(Version, served, exe, signature)
	plan, bad := updateAction(Version, served, force, check, sourceBuild)
	if plan.UpToDate {
		s.printer.Result(lo.Assign(result, map[string]any{"updated": false}), func(w io.Writer) {
			fmt.Fprintf(w, "whisk %s is up to date (%s).\n", Version, signature)
		})
		return nil
	}
	if plan.Available {
		s.printer.Result(lo.Assign(result, map[string]any{"updated": false, "available": true}), func(w io.Writer) {
			fmt.Fprintf(w, "whisk %s is available (running %s). Run whisk update to install it.\n", served, Version)
		})
		return nil
	}
	if bad != nil {
		return bad
	}
	return s.installRelease(base, exe, served, result, force)
}

func (s *session) installRelease(base, exe, served string, result map[string]any, force bool) error {
	sums, err := s.fetchText(base + "/SHA256SUMS")
	if err != nil {
		return err
	}
	signed, err := s.verifySums(base, []byte(sums))
	if err != nil {
		return err
	}
	stamp, stamped := release.ParseStamp(sums)
	stale := stampRefusal(base, release.CheckStamp(releasedAt(), signed, stamp, stamped, force), stamp, Version)
	if stale != nil {
		return stale
	}
	named := namedVersion(served, stamp, stamped)
	name := release.AssetName(runtime.GOOS, runtime.GOARCH)
	want, unlisted := wantedDigest(base, sums, name)
	if unlisted != nil {
		return unlisted
	}
	s.printer.Progress("downloading %s %s", name, named)
	data, err := s.fetchBytes(base + "/" + name)
	if err != nil {
		return err
	}
	mismatch := digestMismatch(name, want, data)
	if mismatch != nil {
		return mismatch
	}
	if err := s.install(exe, data, named); err != nil {
		return err
	}
	s.printer.Result(lo.Assign(result, map[string]any{"latest": named, "updated": true, "signature_verified": signed}), func(w io.Writer) {
		fmt.Fprintf(w, "Updated whisk %s → %s at %s (checksum ok, %s).\n", Version, named, exe, signatureWords(signed))
	})
	return nil
}

func (s *session) verifySums(base string, sums []byte) (bool, error) {
	pinned := release.Pinned([]string{ReleasePublicKey, ReleasePublicKeyNext})
	keyed := ReleasePublicKey != ""
	if !keyed {
		s.printer.Progress("this build embeds no release key; verifying the checksum only")
		return false, nil
	}
	sig, err := s.fetchText(base + "/SHA256SUMS.sig")
	missing := isNotFound(err)
	if missing {
		return false, signatureRefusal(base, false, nil)
	}
	if err != nil {
		return false, err
	}
	ok, err := release.VerifyAny(pinned, sums, sig)
	bad := signatureRefusal(base, true, secondSignature(err, sums))
	if bad != nil {
		return false, bad
	}
	return ok, nil
}

func secondSignature(err error, sums []byte) error {
	more := needsMLDSA(err, ReleasePublicKeyMLDSA)
	if more {
		return release.VerifyMLDSA(ReleasePublicKeyMLDSA, sums)
	}
	return err
}

func (s *session) fetchText(url string) (string, error) {
	b, err := s.fetchBytes(url)
	return string(b), err
}

func (s *session) fetchBytes(url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "whisk-cli/"+Version+" ("+runtime.GOOS+")")
	secure := webAddress(url)
	bad := insecureRelease(url, secure)
	if bad != nil {
		return nil, bad
	}
	client := runhttp.Client(releaseFetch)
	client.CheckRedirect = api.SafeRedirect
	resp, err := client.Do(req)
	if err != nil {
		return nil, releaseUnreachable(url, err)
	}
	defer resp.Body.Close()
	b, readErr := releaseBody(resp)
	failure := releaseFetchError(url, resp.StatusCode, readErr)
	if failure != nil {
		return nil, failure
	}
	return b, nil
}

func (s *session) releaseBase() string {
	v := s.env.Getenv("WHISK_RELEASE_URL")
	given := v != ""
	if given {
		return strings.TrimRight(v, "/")
	}
	return s.dashboard() + "/dl"
}

func (s *session) executable() (string, error) {
	path, err := s.runningBinary()
	if err != nil {
		return "", output.New("UPDATE_FAILED", "The running binary's path is unknown: "+err.Error(), "Reinstall with the install script from CLI.md §2.", nil)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path, nil
	}
	return resolved, nil
}

func (s *session) runningBinary() (string, error) {
	given := s.env.Executable != ""
	if given {
		return s.env.Executable, nil
	}
	return os.Executable()
}

const releaseFetch = 5 * time.Minute

const tryRun = 60 * time.Second

func (s *session) install(exe string, data []byte, served string) error {
	unwritable := func(err error) error { return unwritableBinary(exe, err) }
	staged, err := stageExecutable(exe, data, runtime.GOOS)
	if err != nil {
		return unwritable(err)
	}
	s.printer.Progress("checking whisk %s runs on this computer", served)
	if err := s.tryBinary(staged); err != nil {
		_ = os.Remove(staged)
		return refusedToRun(served, Version, runtime.GOOS, err)
	}
	if err := swapExecutable(exe, staged, runtime.GOOS); err != nil {
		_ = os.Remove(staged)
		return unwritable(err)
	}
	return nil
}

func (s *session) tryBinary(path string) error {
	out, err := s.binaryTrial()(s.ctx, path, "version")
	return triedOutput(s.program(), out, err)
}

func (s *session) binaryTrial() func(context.Context, string, ...string) ([]byte, error) {
	if s.env.TryBinary != nil {
		return s.env.TryBinary
	}
	return func(ctx context.Context, path string, args ...string) ([]byte, error) {
		return run.Command(ctx, tryRun, path, args...).CombinedOutput()
	}
}

func stageExecutable(path string, data []byte, goos string) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), stagePattern(goos))
	if err != nil {
		return "", err
	}
	if err := fillExecutable(tmp, data); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

func fillExecutable(tmp *os.File, data []byte) error {
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Chmod(tmp.Name(), 0o755)
}

func swapExecutable(path, staged, goos string) error {
	old := path + ".old"
	_ = os.Remove(old)
	windows := goos == "windows"
	if windows {
		return swapAside(path, staged, old)
	}
	return os.Rename(staged, path)
}

func swapAside(path, staged, old string) error {
	err := os.Rename(path, old)
	absent := os.IsNotExist(err)
	if err != nil && !absent {
		return err
	}
	if err := os.Rename(staged, path); err != nil {
		_ = os.Rename(old, path)
		return err
	}
	return nil
}

func releasedAt() int64 {
	var t int64
	if _, err := fmt.Sscan(Released, &t); err != nil {
		return 0
	}
	return t
}

func releaseBody(resp *http.Response) ([]byte, error) {
	wanted := releaseBodyWanted(resp.StatusCode)
	if wanted {
		return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	}
	return nil, nil
}
