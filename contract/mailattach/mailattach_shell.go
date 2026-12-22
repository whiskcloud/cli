//purity:shell

package mailattach

import (
	"archive/zip"
	"bytes"

	"github.com/whisk-run/contract/over"
)

func Check(files []File) *Problem {
	if p := unsendable(files); p != nil {
		return p
	}
	return programs(files, over.Map(files, func(f File) []string { return zipEntries(f.Content) }))
}

func zipEntries(b []byte) []string {
	zipped := bytes.HasPrefix(b, []byte("PK\x03\x04"))
	if !zipped {
		return nil
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil
	}
	return over.Map(z.File, func(f *zip.File) string { return f.Name })
}
