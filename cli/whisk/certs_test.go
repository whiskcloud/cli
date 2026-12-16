package whisk

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
)

func TestExtraRootSources(t *testing.T) {
	cases := []struct {
		name       string
		goos       string
		file, dirs string
		use        bool
		files      []string
		dirList    []string
	}{
		{"Linux keeps Go's own choice", "linux", "/certs/bundle.pem", "", false, nil, nil},
		{"no variable keeps the store alone", "windows", "", "", false, nil, nil},
		{"Windows adds the file to the store", "windows", "/certs/bundle.pem", "", true, []string{"/certs/bundle.pem"}, nil},
		{"macOS adds the file to the keychain", "darwin", "/certs/bundle.pem", "", true, []string{"/certs/bundle.pem"}, nil},
		{"iOS has a store too", "ios", "", "/a", true, nil, []string{"/a"}},
		{"a directory list", "windows", "", "/a" + string(os.PathListSeparator) + "/b", true, nil, []string{"/a", "/b"}},
		{"file and directory", "darwin", "/f.pem", "/d", true, []string{"/f.pem"}, []string{"/d"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			use, files, dirs := extraRootSources(c.goos, c.file, c.dirs)
			if use != c.use || !slices.Equal(files, c.files) || !slices.Equal(dirs, c.dirList) {
				t.Errorf("extraRootSources = %v, %v, %v", use, files, dirs)
			}
		})
	}
}

type fakeEntry struct {
	name string
	dir  bool
}

func (f fakeEntry) Name() string               { return f.name }
func (f fakeEntry) IsDir() bool                { return f.dir }
func (f fakeEntry) Type() os.FileMode          { return 0 }
func (f fakeEntry) Info() (os.FileInfo, error) { return nil, nil }

func TestCertFilesInAndPoolUsable(t *testing.T) {
	got := certFilesIn("/certs", []os.DirEntry{fakeEntry{"a.pem", false}, fakeEntry{"sub", true}, fakeEntry{"b.crt", false}})
	if !slices.Equal(got, []string{"/certs/a.pem", "/certs/b.crt"}) {
		t.Errorf("certFilesIn = %v", got)
	}
	if got := certFilesIn("/certs", nil); len(got) != 0 {
		t.Errorf("no entries: %v", got)
	}
	cases := []struct {
		name string
		pool *x509.CertPool
		err  error
		want bool
	}{
		{"store read", x509.NewCertPool(), nil, true},
		{"no store", nil, errors.New("no store"), false},
		{"nil pool", nil, nil, false},
	}
	for _, c := range cases {
		if got := poolUsable(c.pool, c.err); got != c.want {
			t.Errorf("%s: poolUsable = %v", c.name, got)
		}
	}
}

func TestExtraRootsReadsCertDir(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/proxy.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	pool := extraRoots("windows", func(k string) string { return map[string]string{"SSL_CERT_DIR": dir}[k] },
		func() (*x509.CertPool, error) { return x509.NewCertPool(), nil }, os.ReadFile, os.ReadDir)
	if _, err := srv.Certificate().Verify(x509.VerifyOptions{Roots: pool, DNSName: "example.com"}); err != nil {
		t.Fatalf("a certificate in SSL_CERT_DIR is trusted: %v", err)
	}
}
