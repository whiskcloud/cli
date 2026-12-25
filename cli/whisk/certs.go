package whisk

import (
	"crypto/x509"
	"os"
	"path/filepath"

	"github.com/samber/lo"
)

func platformStore(goos string) bool {
	return goos == "windows" || goos == "darwin" || goos == "ios"
}

func extraRootSources(goos, file, dirs string) rootSources {
	if !platformStore(goos) || (file == "" && dirs == "") {
		return rootSources{}
	}
	return rootSources{Use: true, Files: lo.Compact([]string{file}), Dirs: lo.Compact(filepath.SplitList(dirs))}
}

func certFilesIn(dir string, entries []os.DirEntry) []string {
	return lo.FilterMap(entries, func(e os.DirEntry, _ int) (string, bool) { return filepath.Join(dir, e.Name()), !e.IsDir() })
}

func poolUsable(pool *x509.CertPool, err error) bool {
	return err == nil && pool != nil
}

type rootSources struct {
	Use         bool
	Files, Dirs []string
}
