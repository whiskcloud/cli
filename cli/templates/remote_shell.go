//purity:shell

package templates

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
)

func FromArchive(r io.Reader) (map[string]File, error) {
	zr, err := gzip.NewReader(io.LimitReader(r, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("the template is not a gzip archive: %w", err)
	}
	tr := tar.NewReader(zr)
	out := map[string]File{}
	var top string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return wholeTemplate(out)
		}
		if err != nil {
			return nil, fmt.Errorf("the template archive is damaged: %w", err)
		}
		folder, _ := archiveParts(h.Name)
		top = cmp.Or(top, folder)
		clean, keep, refused := checkEntry(h, top, len(out))
		if refused != nil {
			return nil, refused
		}
		if !keep {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(tr, maxFile))
		if readErr != nil {
			return nil, fmt.Errorf("the template archive is damaged: %w", readErr)
		}
		out[clean] = File{Mode: archivedMode(h.Mode), Content: string(body)}
	}
}
