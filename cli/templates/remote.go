package templates

import (
	"archive/tar"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

var Remote = map[string]string{"shop": "shop", "site": "site"}

const RemoteBase = "https://github.com/whiskcloud"

const (
	maxArchive = 64 << 20
	maxFile    = 16 << 20
	maxFiles   = 5000
)

var released = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}-[0-9a-f]{7,40}$`)

func ArchiveURL(base, repo, version string) string {
	return strings.TrimRight(base, "/") + "/" + repo + "/archive/" + archiveRef(version) + ".tar.gz"
}

func archiveRef(version string) string {
	if released.MatchString(version) {
		return "refs/tags/" + version
	}
	return "refs/heads/main"
}

func archiveParts(name string) (string, string) {
	first, rest, _ := strings.Cut(strings.TrimPrefix(name, "./"), "/")
	return first, rest
}

func checkEntry(h *tar.Header, top string, held int) (string, bool, error) {
	first, rest := archiveParts(h.Name)
	if first != top {
		return "", false, fmt.Errorf("the template archive holds %s outside its folder", h.Name)
	}
	switch h.Typeflag {
	case tar.TypeDir, tar.TypeXGlobalHeader:
		return "", false, nil
	case tar.TypeReg:
	default:
		return "", false, fmt.Errorf("the template archive holds %s, which is not a plain file", h.Name)
	}
	clean := path.Clean(rest)
	if rest == "" || clean != rest || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false, fmt.Errorf("the template archive holds a path that will not do: %s", h.Name)
	}
	if h.Size > maxFile {
		return "", false, fmt.Errorf("the template's %s is larger than %d MB", clean, maxFile>>20)
	}
	if held >= maxFiles {
		return "", false, fmt.Errorf("the template holds more than %d files", maxFiles)
	}
	return clean, true, nil
}

func archivedMode(mode int64) fs.FileMode {
	if mode&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

func wholeTemplate(files map[string]File) (map[string]File, error) {
	if len(files) == 0 {
		return nil, errors.New("the template archive is empty")
	}
	if _, ok := files["whisk.yaml"]; !ok {
		return nil, errors.New("the template has no whisk.yaml")
	}
	return files, nil
}
