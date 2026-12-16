//purity:shell
package whisk

import (
	"io"
	"os"
)

func openDump(path string) (*os.File, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, dumpOpenError(path, err)
	}
	info, statErr := f.Stat()
	head := make([]byte, len(dumpMagic))
	_, readErr := io.ReadFull(f, head)
	_, seekErr := f.Seek(0, io.SeekStart)
	problem := dumpProblem(info, statErr, readErr, head, seekErr)
	if problem != nil {
		f.Close()
		return nil, 0, dumpError(path, problem)
	}
	return f, dumpSize(info), nil
}
