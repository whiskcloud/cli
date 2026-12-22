//purity:shell

package doctor

import (
	"os"
	"path/filepath"

	"github.com/samber/lo"
)

func w004(r Repo, _ Context) outcome {
	folders := staticFolders(r.Manifest)
	onDisk := lo.Map(folders, func(f staticFolder, _ int) bool { return isDir(filepath.Join(r.Dir, filepath.FromSlash(f.dir))) })
	return missingStatic(r, folders, onDisk)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
