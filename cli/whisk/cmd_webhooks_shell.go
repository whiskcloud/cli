//purity:shell

package whisk

import (
	"os"

	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/contract/manifest"
)

func addWebhookEntry(path, name, preset, secret, handler string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, manifestMissing(path)
	}
	text, addedSecret, err := addWebhookEntryText(manifest.Parse, string(raw), name, preset, secret, handler)
	if err != nil {
		return false, err
	}
	return addedSecret, safefile.WriteFile(path, []byte(text), 0o644)
}
