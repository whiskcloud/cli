//purity:shell

package inbound

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
)

func defaultName(ctype string, n int) string {
	known, _ := mime.ExtensionsByType(ctype)
	return fmt.Sprintf("attachment-%d%s", n, extension(ctype, known))
}

func unquoted(body []byte) []byte {
	out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(body)))
	if err != nil {
		return body
	}
	return out
}
