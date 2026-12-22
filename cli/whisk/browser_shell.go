//purity:shell

package whisk

import (
	"context"
	"net/url"
	"runtime"

	"github.com/whisk-run/contract/run"
)

func openBrowser(raw string) {
	allowed := webAddress(raw)
	if !allowed {
		return
	}
	name, args := opener(runtime.GOOS, raw)
	_ = run.Process(context.Background(), name, args...).Start()
}

func webAddress(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return webURL(u)
}
