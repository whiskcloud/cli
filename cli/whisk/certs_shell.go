//purity:shell

package whisk

import (
	"crypto/x509"
	"os"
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
