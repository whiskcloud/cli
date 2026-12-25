package whisk

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/release"
)

func releaseServer(t *testing.T, version string, binary []byte, sums string, sig string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	name := release.AssetName(runtime.GOOS, runtime.GOARCH)
	mux.HandleFunc("GET /dl/VERSION", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(version + "\n")) })
	mux.HandleFunc("GET /dl/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sums)) })
	mux.HandleFunc("GET /dl/SHA256SUMS.sig", func(w http.ResponseWriter, r *http.Request) {
		if sig == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(sig + "\n"))
	})
	mux.HandleFunc("GET /dl/"+name, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(binary) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	return httptest.NewServer(mux)
}

func runUpdate(t *testing.T, exe, base string, args ...string) result {
	t.Helper()
	return runUpdateBuild(t, false, exe, base, args...)
}

func startsAsWhisk(ctx context.Context, path string, args ...string) ([]byte, error) {
	return []byte("whisk v9.9.9 (api 1, conventions 1)\n"), nil
}

func runUpdateBuild(t *testing.T, source bool, exe, base string, args ...string) result {
	t.Helper()
	return runUpdateTrying(t, source, startsAsWhisk, exe, base, args...)
}

func runUpdateTrying(t *testing.T, source bool, try func(context.Context, string, ...string) ([]byte, error), exe, base string, args ...string) result {
	t.Helper()
	was := sourceBuild
	sourceBuild = source
	defer func() { sourceBuild = was }()
	var out, errb bytes.Buffer
	env := map[string]string{"WHISK_RELEASE_URL": base}
	e := Env{Stdout: &out, Stderr: &errb, Dir: t.TempDir(), ConfigDir: t.TempDir(), Store: &memStore{m: map[string]config.Credential{}}, Executable: exe, TryBinary: try, Getenv: func(k string) string { return env[k] }}
	code := Run(context.Background(), append([]string{"update"}, args...), e)
	r := result{Code: code, Stdout: out.String(), Stderr: errb.String()}
	if lines := jsonLines(r.Stdout); len(lines) > 0 {
		r.JSON = lines[len(lines)-1]
	}
	return r
}

func fakeExe(t *testing.T) string {
	dir := t.TempDir()
	path := filepath.Join(dir, "whisk")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	must(t, os.WriteFile(path, []byte("old binary"), 0o755))
	return path
}

func TestUpdateReplacesTheBinaryAfterChecksum(t *testing.T) {
	withoutReleaseKey(t)
	binary := []byte("new binary bytes")
	name := release.AssetName(runtime.GOOS, runtime.GOARCH)
	srv := releaseServer(t, "v9.9.9", binary, release.Digest(binary)+"  "+name+"\n", "")
	defer srv.Close()
	exe := fakeExe(t)

	r := runUpdate(t, exe, srv.URL+"/dl", "--json")
	if r.Code != 0 || r.JSON["updated"] != true || r.JSON["latest"] != "v9.9.9" || r.JSON["signature_verified"] != false {
		t.Fatalf("update: %+v", r)
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "new binary bytes" {
		t.Fatalf("binary not replaced: %q", got)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(exe); info.Mode()&0o111 == 0 {
			t.Fatal("the new binary is not executable")
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range entries {
		if e.Name() != filepath.Base(exe) && e.Name() != filepath.Base(exe)+".old" {
			t.Fatalf("leftover %s", e.Name())
		}
	}
}

func TestUpdateAction(t *testing.T) {
	cases := []struct {
		name                string
		current, served     string
		force, check, build bool
		want                updatePlan
		code                string
	}{
		{"same version", "v1", "v1", false, false, false, updatePlan{UpToDate: true}, ""},
		{"same version, with spaces", "v1", " v1\n", false, false, false, updatePlan{UpToDate: true}, ""},
		{"nothing served", "v1", "", false, false, false, updatePlan{UpToDate: true}, ""},
		{"same version, check", "v1", "v1", false, true, false, updatePlan{UpToDate: true}, ""},
		{"same version, source build", "v1", "v1", false, false, true, updatePlan{UpToDate: true}, ""},
		{"newer, check", "v1", "v2", false, true, false, updatePlan{Available: true}, ""},
		{"newer, check, source build", "v1", "v2", false, true, true, updatePlan{Available: true}, ""},
		{"newer", "v1", "v2", false, false, false, updatePlan{}, ""},
		{"same version, forced", "v1", "v1", true, false, false, updatePlan{}, ""},
		{"same version, forced check", "v1", "v1", true, true, false, updatePlan{Available: true}, ""},
		{"newer, source build", "v1", "v2", false, false, true, updatePlan{}, "UPDATE_FAILED"},
		{"forced, source build", "v1", "v1", true, false, true, updatePlan{}, "UPDATE_FAILED"},
	}
	for _, c := range cases {
		got, err := updateAction(c.current, c.served, c.force, c.check, c.build)
		if got != c.want || (err == nil) != (c.code == "") || (err != nil && (err.Code != c.code || !strings.Contains(err.Fix, "make cli") || err.Details["served"] != c.served)) {
			t.Errorf("%s: got %+v %v", c.name, got, err)
		}
	}
}

func TestWantedDigest(t *testing.T) {
	name := release.AssetName(runtime.GOOS, runtime.GOARCH)
	want := release.Digest([]byte("good"))
	got, err := wantedDigest("https://x/dl", want+"  "+name+"\n", name)
	if got != want || err != nil {
		t.Errorf("listed: %q %v", got, err)
	}
	got, err = wantedDigest("https://x/dl", "abcd  whisk_plan9_mips\n", name)
	if got != "" || err == nil || err.Code != "UPDATE_FAILED" || err.Message != "SHA256SUMS at https://x/dl has no entry for "+name+"." || err.Details["asset"] != name {
		t.Errorf("missing: %q %+v", got, err)
	}
}

func TestDigestMismatch(t *testing.T) {
	good := release.Digest([]byte("good"))
	if err := digestMismatch("whisk_linux_amd64", good, []byte("good")); err != nil {
		t.Errorf("matching: %+v", err)
	}
	err := digestMismatch("whisk_linux_amd64", good, []byte("evil"))
	if err == nil || err.Code != "UPDATE_FAILED" || err.Message != "The downloaded whisk_linux_amd64 does not match SHA256SUMS." ||
		err.Details["want"] != good || err.Details["got"] != release.Digest([]byte("evil")) {
		t.Errorf("mismatch: %+v", err)
	}
}

func TestSignatureRefusal(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
		text string
	}{
		{"verified", nil, "", ""},
		{"wrong key", errors.New("bad signature"), "UPDATE_FAILED", "The release is not signed by the keys this build trusts: bad signature"},
	}
	for _, c := range cases {
		got := signatureRefusal("https://x/dl", c.err)
		if (got == nil) != (c.code == "") || (got != nil && (got.Code != c.code || got.Message != c.text || got.Details["url"] != "https://x/dl/SHA256SUMS.sig")) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	for _, c := range []struct {
		prior error
		key   string
		want  bool
	}{{nil, "key", true}, {nil, "", false}, {errors.New("x"), "key", false}, {errors.New("x"), "", false}} {
		if got := needsMLDSA(c.prior, c.key); got != c.want {
			t.Errorf("needsMLDSA(%v, %q) = %v", c.prior, c.key, got)
		}
	}
}

func TestStampRefusal(t *testing.T) {
	stamp := release.Stamp{Version: "v9.9.1", Released: 1690000000}
	cases := []struct {
		name         string
		released     int64
		signed       bool
		stamp        release.Stamp
		stamped      bool
		force        bool
		code, detail string
	}{
		{"signed and stamped, newer", 1700000000, true, release.Stamp{Version: "v9.9.9", Released: 1700000100}, true, false, "", ""},
		{"signed and unstamped", 1700000000, true, release.Stamp{}, false, false, "UPDATE_FAILED", "url"},
		{"signed and unstamped, forced", 1700000000, true, release.Stamp{}, false, true, "UPDATE_FAILED", "url"},
		{"unsigned and unstamped", 1700000000, false, release.Stamp{}, false, false, "", ""},
		{"stamped older", 1700000000, true, stamp, true, false, "UPDATE_FAILED", "served"},
		{"stamped older, forced", 1700000000, true, stamp, true, true, "", ""},
		{"stamped older, this build has no release time", 0, true, stamp, true, false, "", ""},
	}
	for _, c := range cases {
		got := stampRefusal("https://x/dl", release.CheckStamp(c.released, c.signed, c.stamp, c.stamped, c.force), c.stamp, "v9.9.9")
		if (got == nil) != (c.code == "") || (got != nil && (got.Code != c.code || got.Details[c.detail] == nil)) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	older := stampRefusal("https://x/dl", release.RefuseOlder, stamp, "v9.9.9")
	if older.Message != "The platform serves whisk v9.9.1, built before this one (v9.9.9); installing it would go back to an older version." || older.Fix != "Keep this version. If you mean to go back, run whisk update --force." {
		t.Errorf("older = %+v", older)
	}
	if got := namedVersion("v9.9.12", stamp, true); got != "v9.9.1" {
		t.Errorf("a stamp names the version: %q", got)
	}
	if got := namedVersion("v9.9.12", release.Stamp{}, false); got != "v9.9.12" {
		t.Errorf("no stamp keeps the served version: %q", got)
	}
}

func TestReleaseFetchError(t *testing.T) {
	const url = "https://whisk.run/dl/whisk_linux_amd64"
	cases := []struct {
		name    string
		status  int
		readErr error
		code    string
		exit    int
	}{
		{"served whole", 200, nil, "", 0},
		{"not found", 404, nil, "NOT_FOUND", 0},
		{"server error", 500, nil, "UPDATE_FAILED", 0},
		{"redirect left unfollowed", 302, nil, "UPDATE_FAILED", 0},
		{"cut off", 200, io.ErrUnexpectedEOF, "PLATFORM_UNAVAILABLE", 0},
		{"not found beats a read error", 404, io.ErrUnexpectedEOF, "NOT_FOUND", 0},
	}
	for _, c := range cases {
		got := releaseFetchError(url, c.status, c.readErr)
		if (got == nil) != (c.code == "") || (got != nil && (got.Code != c.code || got.Details["url"] != url)) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	if got := releaseFetchError(url, 500, nil); got.Details["status"] != 500 || got.Message != url+" answered HTTP 500." {
		t.Errorf("500 = %+v", got)
	}
	if got := releaseFetchError(url, 200, io.ErrUnexpectedEOF); output.ExitCode(got) != output.ExitUnavailable {
		t.Errorf("a cut-off download exits %d, want %d", output.ExitCode(got), output.ExitUnavailable)
	}
	for status, want := range map[int]bool{200: true, 404: false, 500: false, 204: false} {
		if releaseBodyWanted(status) != want {
			t.Errorf("releaseBodyWanted(%d) = %v", status, !want)
		}
	}
	if insecureRelease(url, true) != nil || insecureRelease("http://example.com/dl", false) == nil || insecureRelease("http://example.com/dl", false).Details["url"] != "http://example.com/dl" {
		t.Error("insecureRelease")
	}
	if got := releaseUnreachable(url, errors.New("refused")); got.Code != "PLATFORM_UNAVAILABLE" || got.Message != "The release could not be fetched from "+url+": refused" {
		t.Errorf("unreachable = %+v", got)
	}
}

func withoutReleaseKey(t *testing.T) {
	old := ReleasePublicKey
	ReleasePublicKey = ""
	t.Cleanup(func() { ReleasePublicKey = old })
}

func TestSignatureUnread(t *testing.T) {
	var e *output.Error
	if err := signatureUnread("https://x/dl", &api.Error{Code: "NOT_FOUND"}); !errors.As(err, &e) || e.Code != "UPDATE_FAILED" ||
		e.Message != "The platform serves no SHA256SUMS.sig, and this build requires a signed release." || e.Details["url"] != "https://x/dl/SHA256SUMS.sig" {
		t.Errorf("no signature served: %v", err)
	}
	late := errors.New("late")
	if err := signatureUnread("https://x/dl", late); !errors.Is(err, late) {
		t.Errorf("a signature that could not be read: %v", err)
	}
}

func TestReleaseBuild(t *testing.T) {
	was := Version
	t.Cleanup(func() { Version = was })
	for _, c := range []struct {
		version string
		want    bool
	}{{"dev", false}, {"1.8.0", true}} {
		Version = c.version
		if got := ReleaseBuild(); got != c.want {
			t.Errorf("ReleaseBuild at %s = %v", c.version, got)
		}
	}
}
