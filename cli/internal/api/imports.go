package api

import (
	"io"
	"strings"
	"time"

	"github.com/whisk-run/contract/apitypes"
)

type ImportAuthorisation = apitypes.DatabaseImportAuthorisation

const uploadWindow = 6 * time.Hour

type counting struct {
	r      io.Reader
	n      int64
	report func(int64)
}

func quoted(filename string) string {
	return strings.ReplaceAll(strings.ReplaceAll(filename, `\`, `\\`), `"`, `\"`)
}

func formLength(head []byte, file int64, tail []byte) int64 {
	return int64(len(head)) + file + int64(len(tail))
}
