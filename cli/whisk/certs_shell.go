//purity:shell

package whisk

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"runtime"
	"slices"

	"github.com/samber/lo"
)

func extraRoots(goos string, getenv func(string) string, system func() (*x509.CertPool, error),
	readFile func(string) ([]byte, error), readDir func(string) ([]os.DirEntry, error)) *x509.CertPool {
	use, files, dirs := extraRootSources(goos, getenv("SSL_CERT_FILE"), getenv("SSL_CERT_DIR"))
	if !use {
		return nil
	}
	pool, err := system()
	usable := poolUsable(pool, err)
	if !usable {
		return nil
	}
	listed := lo.FlatMap(dirs, func(dir string, _ int) []string {
		entries, _ := readDir(dir)
		return certFilesIn(dir, entries)
	})
	for _, path := range slices.Concat(files, listed) {
		if pem, err := readFile(path); err == nil {
			pool.AppendCertsFromPEM(pem)
		}
	}
	return pool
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
	set := value != ""
	if set {
		_ = os.Setenv(key, value)
	}
}
