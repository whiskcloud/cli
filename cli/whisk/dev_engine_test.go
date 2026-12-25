package whisk

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/manifest"
)

func TestEngineName(t *testing.T) {
	if engineName("windows") != "engine.exe" || engineName("darwin") != "engine" {
		t.Error("the engine is engine, engine.exe on Windows")
	}
}

func TestEngineStart(t *testing.T) {
	for _, c := range []struct {
		name     string
		have     string
		signedIn bool
		want     engineStep
	}{
		{"signed in, nothing kept", "", true, engineFetch},
		{"signed in, one kept", "abc", true, engineFetch},
		{"signed out, one kept runs offline", "abc", false, engineUseKept},
		{"signed out, nothing kept", "", false, engineNeedAuth},
	} {
		if got := engineStart(c.have, c.signedIn); got != c.want {
			t.Errorf("%s: %d", c.name, got)
		}
	}
	e := engineAuthRequired("A shop runs on Whisk's commerce engine")
	if e.Code != "AUTH_REQUIRED" || !strings.Contains(e.Message, "signed in") || !strings.Contains(e.Fix, "whisk login") {
		t.Errorf("%+v", e)
	}
}

func TestEngineAfter(t *testing.T) {
	down := &api.Unavailable{Err: errors.New("no route")}
	for _, c := range []struct {
		name    string
		have    string
		err     error
		current bool
		want    engineStep
	}{
		{"a new engine", "abc", nil, false, engineInstall},
		{"nothing kept before", "", nil, false, engineInstall},
		{"the kept one is current", "abc", nil, true, engineUseKept},
		{"unreachable with one kept", "abc", down, false, engineOffline},
		{"unreachable with none kept", "", down, false, engineFailed},
		{"refused by the platform", "abc", &api.Error{Code: "AUTH_REQUIRED"}, false, engineFailed},
	} {
		if got := engineAfter(c.have, c.err, c.current); got != c.want {
			t.Errorf("%s: %d", c.name, got)
		}
	}
}

func TestEngineDigests(t *testing.T) {
	if err := digestUnnamed("commerce engine", ""); err == nil || !strings.Contains(err.Error(), "the platform named no digest for it.") {
		t.Error("an engine with no digest is refused")
	}
	if err := digestUnnamed("commerce engine", "abc"); err != nil {
		t.Error("a named digest is refused")
	}
	if err := engineMismatch("commerce engine", "a", "b"); err == nil || !strings.Contains(err.Error(), "what arrived is not what the platform named.") {
		t.Error("an engine that does not match is refused")
	}
	if err := engineMismatch("commerce engine", "a", "a"); err != nil {
		t.Error("a matching engine is refused")
	}
	for _, c := range []struct{ computed, recorded, want string }{
		{"abc", "abc\n", "abc"}, {"abc", "abc", "abc"}, {"abc", "tampered\n", ""}, {"abc", "", ""},
	} {
		if got := matchingDigest(c.computed, c.recorded); got != c.want {
			t.Errorf("matchingDigest(%q, %q) = %q", c.computed, c.recorded, got)
		}
	}
	if e := engineFailure("commerce engine", "boom"); e.Code != "PLATFORM_UNAVAILABLE" || e.Message != "Whisk's commerce engine could not be downloaded: boom" || !strings.Contains(e.Fix, "whisk feedback") {
		t.Errorf("%+v", e)
	}
	dir, path := engineLocation("/c", contentKind, "windows")
	if dir != filepath.Join("/c", "content-engine") || path != filepath.Join("/c", "content-engine", "content.exe") {
		t.Errorf("%s %s", dir, path)
	}
}

func TestKeepEngineWritesAnExecutableWithItsDigest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "engine")
	path := filepath.Join(dir, "engine")
	program := "\x7fELF engine one"
	sum := sha256.Sum256([]byte(program))
	digest := hex.EncodeToString(sum[:])
	if err := keepEngine(dir, path, api.Engine{Body: io.NopCloser(strings.NewReader(program)), Digest: digest}, "commerce engine"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != program {
		t.Fatalf("kept %q %v", b, err)
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm()&0o100 == 0 {
		t.Errorf("the engine is executable: %v", st.Mode())
	}
	if keptEngine(path) != digest {
		t.Error("the engine kept is not recognised")
	}
	err := keepEngine(dir, path, api.Engine{Body: io.NopCloser(strings.NewReader("changed on the way")), Digest: digest}, "commerce engine")
	if err == nil || !strings.Contains(err.Error(), "not what the platform named") {
		t.Errorf("an engine that does not match its digest is refused: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != program {
		t.Errorf("the engine kept before stays: %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("a temporary file was left behind: %v", entries)
	}
	if err := os.WriteFile(path, []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	if keptEngine(path) != "" {
		t.Error("a kept engine that no longer matches its digest is run")
	}
}

func TestDevRunOf(t *testing.T) {
	both := manifest.Manifest{Commerce: "medusa", Content: "payload"}
	for _, c := range []struct {
		name         string
		down, status bool
		m            manifest.Manifest
		want         devRun
	}{
		{"both engines", false, false, both, devRun{Commerce: true, Content: true}},
		{"no engine", false, false, manifest.Manifest{Commerce: "none", Content: "none"}, devRun{}},
		{"stopping", true, false, both, devRun{Down: true}},
		{"asking how it stands", false, true, both, devRun{Status: true}},
	} {
		if got := devRunOf(c.down, c.status, c.m); got != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
