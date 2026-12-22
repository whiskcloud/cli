package gitcmd

import (
	"strings"
)

func RemoteDisagrees(remote, gitURL string) bool {
	norm := func(u string) string { return strings.TrimSuffix(strings.TrimSpace(u), "/") }
	return norm(remote) != "" && norm(remote) != norm(gitURL)
}
