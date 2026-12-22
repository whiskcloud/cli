//purity:shell

package stub

import (
	"crypto/rand"
	"encoding/base64"
	"time"
)

func newULID() string {
	at := time.Now()
	return ulidText(uint64(at.UnixMilli()), randomBytes(10))
}

func randomToken(n int) string { return base64.RawURLEncoding.EncodeToString(randomBytes(n)) }

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}
