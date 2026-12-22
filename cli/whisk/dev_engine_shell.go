//purity:shell

package whisk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"runtime"

	"github.com/whisk-run/cli/internal/api"
)

func keptEngine(path string) string {
	recorded, err := os.ReadFile(path + ".sha256")
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return matchingDigest(hex.EncodeToString(h.Sum(nil)), string(recorded))
}

func (s *session) devEngine() (string, error) { return s.devEngineOf(commerceKind) }

func (s *session) devContentEngine() (string, error) { return s.devEngineOf(contentKind) }

func (s *session) devEngineOf(k devEngineKind) (string, error) {
	dir, path := engineLocation(s.cfgDir, k, runtime.GOOS)
	have := keptEngine(path)
	client, _, err := s.client()
	start := engineStart(have, err == nil)
	switch start {
	case engineUseKept:
		return path, nil
	case engineNeedAuth:
		return "", engineAuthRequired(k.needs)
	case engineFetch, engineOffline, engineFailed, engineInstall:
	}
	return s.downloadedEngine(client, k, dir, path, have)
}

func (s *session) downloadedEngine(client *api.Client, k devEngineKind, dir, path, have string) (string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, engineDownload)
	defer cancel()
	got, err := client.DownloadEngineAt(ctx, k.route, runtime.GOOS, runtime.GOARCH, have)
	after := engineAfter(have, err, got.Current)
	switch after {
	case engineFailed:
		return "", wrap(err)
	case engineOffline, engineUseKept:
		for _, note := range keptNotes(after, k.what) {
			s.printer.Progress("%s", note)
		}
		return path, nil
	case engineFetch, engineNeedAuth, engineInstall:
	}
	return s.installEngine(k, dir, path, got)
}

func (s *session) installEngine(k devEngineKind, dir, path string, got api.Engine) (string, error) {
	defer got.Body.Close()
	s.printer.Progress("downloading Whisk's %s for %s/%s", k.what, runtime.GOOS, runtime.GOARCH)
	if err := keepEngine(dir, path, got, k.what); err != nil {
		return "", err
	}
	return path, nil
}

func copiedDigest(dst io.WriteCloser, body io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(io.MultiWriter(dst, h), body)
	cerr := dst.Close()
	return hex.EncodeToString(h.Sum(nil)), firstFailure(err, cerr)
}

func keepEngine(dir, path string, got api.Engine, what string) error {
	if why, refuse := noDigestWhy(got.Digest); refuse {
		return engineFailure(what, why)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return engineFailure(what, err.Error())
	}
	tmp, err := os.CreateTemp(dir, ".engine-")
	if err != nil {
		return engineFailure(what, err.Error())
	}
	defer os.Remove(tmp.Name())
	computed, err := copiedDigest(tmp, got.Body)
	if err != nil {
		return engineFailure(what, err.Error())
	}
	if why, refuse := mismatchWhy(computed, got.Digest); refuse {
		return engineFailure(what, why)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return engineFailure(what, err.Error())
	}
	_ = os.Remove(path)
	if err := os.Rename(tmp.Name(), path); err != nil {
		return engineFailure(what, err.Error())
	}
	if err := os.WriteFile(path+".sha256", []byte(got.Digest+"\n"), 0o600); err != nil {
		return engineFailure(what, err.Error())
	}
	return nil
}
