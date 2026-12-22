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
