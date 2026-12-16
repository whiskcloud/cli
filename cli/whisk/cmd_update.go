package whisk

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/release"
	"github.com/whisk-run/contract/run"
)

type updatePlan struct{ UpToDate, Available bool }

func updateAction(current, served string, force, check, source bool) (updatePlan, *output.Error) {
	switch {
	case !release.Newer(current, served) && !force:
		return updatePlan{UpToDate: true}, nil
	case check:
		return updatePlan{Available: true}, nil
	case source:
		return updatePlan{}, output.New("UPDATE_FAILED", "This whisk was built from Whisk's own source; the platform serves the public build, which would replace it.",
			"Build it again from the repository with make cli.", map[string]any{"served": served, "current": current})
	}
	return updatePlan{}, nil
}

func updateResult(current, served, exe, signature string) map[string]any {
	return map[string]any{"current": current, "latest": served, "path": exe, "signature": signature}
}

func signatureRefusal(base string, sigFound bool, verifyErr error) *output.Error {
	switch {
	case !sigFound:
		return output.New("UPDATE_FAILED", "The platform serves no SHA256SUMS.sig, and this build requires a signed release.", "Do not install an unsigned release; the whisk you have keeps working. Report it with whisk feedback --kind bug --code UPDATE_FAILED.", map[string]any{"url": base + "/SHA256SUMS.sig"})
	case verifyErr != nil:
		return output.New("UPDATE_FAILED", "The release is not signed by the keys this build trusts: "+verifyErr.Error(), "Do not install it. If the key was rotated, reinstall with the install script from https://github.com/Whisk-Hosting/cli/releases/latest/download/install.sh (install.ps1 on Windows); otherwise report it with whisk feedback --kind bug --code UPDATE_FAILED.", map[string]any{"url": base + "/SHA256SUMS.sig"})
	}
	return nil
}

func needsMLDSA(prior error, key string) bool { return prior == nil && key != "" }

func stampRefusal(base string, r release.Refusal, stamp release.Stamp, current string) *output.Error {
	switch r {
	case release.RefuseUnstamped:
		return output.New("UPDATE_FAILED", "The signed release does not say which version it is or when it was built, so it could be an old release served again.", "Do not install it; the whisk you have keeps working. Report it with whisk feedback --kind bug --code UPDATE_FAILED so the release is rebuilt.", map[string]any{"url": base + "/SHA256SUMS"})
	case release.RefuseOlder:
		return output.New("UPDATE_FAILED", fmt.Sprintf("The platform serves whisk %s, built before this one (%s); installing it would go back to an older version.", stamp.Version, current),
			"Keep this version. If you mean to go back, run whisk update --force.", map[string]any{"served": stamp.Version, "current": current})
	}
	return nil
}

func namedVersion(served string, stamp release.Stamp, stamped bool) string {
	return lo.Ternary(stamped, stamp.Version, served)
}

func wantedDigest(base, sums, name string) (string, *output.Error) {
	want, ok := release.ParseSums(sums)[name]
	if !ok {
		return "", output.New("UPDATE_FAILED", fmt.Sprintf("SHA256SUMS at %s has no entry for %s.", base, name), "The release was built without this platform; the whisk you have keeps working. Report it with whisk feedback --kind bug --code UPDATE_FAILED.", map[string]any{"asset": name})
	}
	return want, nil
}

func digestMismatch(name, want string, data []byte) *output.Error {
	got := release.Digest(data)
	if got == want {
		return nil
	}
	return output.New("UPDATE_FAILED", fmt.Sprintf("The downloaded %s does not match SHA256SUMS.", name), "Run whisk update again; if it fails the same way the release on the platform is inconsistent: do not install it, and report it with whisk feedback --kind bug --code UPDATE_FAILED.", map[string]any{"asset": name, "want": want, "got": got})
}

func insecureRelease(url string, secure bool) *output.Error {
	if secure {
		return nil
	}
	return output.New("UPDATE_FAILED", "Releases are fetched only over https, and "+url+" is not.", "Point WHISK_RELEASE_URL (or WHISK_API) at an https address, then run whisk update again.", map[string]any{"url": url})
}

func releaseUnreachable(url string, err error) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", "The release could not be fetched from "+url+": "+err.Error(), "Retry with backoff. WHISK_RELEASE_URL overrides where releases come from.", nil)
}

func releaseBodyWanted(status int) bool { return status == http.StatusOK }

func releaseFetchError(url string, status int, readErr error) *output.Error {
	switch {
	case status == http.StatusNotFound:
		return output.New("NOT_FOUND", url+" is not served by the platform.", "No CLI release is served there yet; the whisk you have keeps working. Report it with whisk feedback --kind bug --code UPDATE_FAILED.", map[string]any{"url": url})
	case status != http.StatusOK:
		return output.New("UPDATE_FAILED", fmt.Sprintf("%s answered HTTP %d.", url, status), "Retry; if it persists, report it with whisk feedback --kind bug --code UPDATE_FAILED.", map[string]any{"url": url, "status": status})
	case readErr != nil:
		return output.New("PLATFORM_UNAVAILABLE", "The download of "+url+" was cut off: "+readErr.Error(), "Retry with backoff. WHISK_RELEASE_URL overrides where releases come from.", map[string]any{"url": url})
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

func (s *session) releaseBase() string {
	if v := s.env.Getenv("WHISK_RELEASE_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return s.dashboard() + "/dl"
}

func (s *session) executable() (string, error) {
	path := s.env.Executable
	if path == "" {
		var err error
		if path, err = os.Executable(); err != nil {
			return "", output.New("UPDATE_FAILED", "The running binary's path is unknown: "+err.Error(), "Reinstall with the install script from CLI.md §2.", nil)
		}
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return path, nil
}

func signatureState() string {
	if ReleasePublicKey == "" {
		return "signatures unverified: this build embeds no release key"
	}
	return "signatures verified"
}

func signatureWords(signed bool) string {
	if signed {
		return "signature verified"
	}
	return "signature unverified: this build embeds no release key"
}

func releaseAddress(raw string) bool { return webAddress(raw) }

const releaseFetch = 5 * time.Minute

const tryRun = 60 * time.Second

func (s *session) install(exe string, data []byte, served string) error {
	unwritable := func(err error) error {
		return output.New("UPDATE_FAILED", "The new binary could not be put in place: "+err.Error(), "Check that "+filepath.Dir(exe)+" is writable, or reinstall with the install script from CLI.md §2.", map[string]any{"path": exe})
	}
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
	try := s.env.TryBinary
	if try == nil {
		try = func(ctx context.Context, path string, args ...string) ([]byte, error) {
			return run.Command(ctx, tryRun, path, args...).CombinedOutput()
		}
	}
	out, err := try(s.ctx, path, "version")
	return triedOutput(s.program(), out, err)
}

func triedOutput(program string, out []byte, err error) error {
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%w: %s", err, shortLine(msg))
		}
		return err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(out)), program+" ") {
		return fmt.Errorf("it printed %q instead of its version", shortLine(strings.TrimSpace(string(out))))
	}
	return nil
}

func shortLine(s string) string {
	s = strings.TrimSpace(firstLine(s))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func refusedToRun(served, current, goos string, err error) error {
	details := map[string]any{"served": served, "current": current, "reason": err.Error()}
	if goos == "windows" {
		return output.New("UPDATE_FAILED", fmt.Sprintf("Windows would not start whisk %s (%s), so whisk %s stays installed and keeps working.", served, err.Error(), current),
			"Nothing to undo. Run whisk update again later; Windows usually allows a new release within a day. Report it with whisk feedback --kind bug --code UPDATE_FAILED if it keeps happening.", details)
	}
	return output.New("UPDATE_FAILED", fmt.Sprintf("whisk %s would not start on this computer (%s), so whisk %s stays installed and keeps working.", served, err.Error(), current),
		"Nothing to undo. Report it with whisk feedback --kind bug --code UPDATE_FAILED, and run whisk update again once a new release is out.", details)
}

func stageExecutable(path string, data []byte, goos string) (string, error) {
	dir := filepath.Dir(path)
	pattern := ".whisk-update-*"
	if goos == "windows" {
		pattern += ".exe"
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		cleanup()
		return "", err
	}
	return tmpName, nil
}

func swapExecutable(path, staged, goos string) error {
	old := path + ".old"
	_ = os.Remove(old)
	if goos == "windows" {
		if err := os.Rename(path, old); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(staged, path); err != nil {
			_ = os.Rename(old, path)
			return err
		}
		return nil
	}
	return os.Rename(staged, path)
}
