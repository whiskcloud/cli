package whisk

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/samber/lo"
)

func platformStore(goos string) bool {
	return goos == "windows" || goos == "darwin" || goos == "ios"
}

func extraRootSources(goos, file, dirs string) (bool, []string, []string) {
	if !platformStore(goos) || (file == "" && dirs == "") {
		return false, nil, nil
	}
	return true, lo.Compact([]string{file}), lo.Compact(filepath.SplitList(dirs))
}

func certFilesIn(dir string, entries []os.DirEntry) []string {
	return lo.FilterMap(entries, func(e os.DirEntry, _ int) (string, bool) { return filepath.Join(dir, e.Name()), !e.IsDir() })
}

func poolUsable(pool *x509.CertPool, err error) bool {
	return err == nil && pool != nil
}

func TrustSystemStoreToo() {
	file, dirs := os.Getenv("SSL_CERT_FILE"), os.Getenv("SSL_CERT_DIR")
	getenv := func(k string) string { return map[string]string{"SSL_CERT_FILE": file, "SSL_CERT_DIR": dirs}[k] }
	system := func() (*x509.CertPool, error) {
		_ = os.Unsetenv("SSL_CERT_FILE")
		_ = os.Unsetenv("SSL_CERT_DIR")
		defer restoreEnv("SSL_CERT_FILE", file)
		defer restoreEnv("SSL_CERT_DIR", dirs)
		return x509.SystemCertPool()
	}
	pool := extraRoots(runtime.GOOS, getenv, system, os.ReadFile, os.ReadDir)
	t, ok := http.DefaultTransport.(*http.Transport)
	if pool == nil || !ok {
		return
	}
	if t.TLSClientConfig == nil {
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	t.TLSClientConfig.RootCAs = pool
}

func restoreEnv(key, value string) {
	if value != "" {
		_ = os.Setenv(key, value)
	}
}
