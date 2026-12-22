package whisk

import (
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
)

func signedLinksText(out apitypes.MediaLinks, loc *time.Location) string {
	links := lo.Map(out.Links, func(l apitypes.MediaLink, _ int) string { return lo.CoalesceOrEmpty(l.URL, l.Path) + "\n" })
	return strings.Join(links, "") + fmt.Sprintf("Anyone with a link can open it until %s.\n", out.ExpiresAt.In(loc).Format("2 Jan 15:04 MST"))
}

func rotatedText(k apitypes.MediaLinkKey, now bool, loc *time.Location) string {
	if now {
		return fmt.Sprintf("New signing key (generation %d). Every link issued before now has stopped working.\n", k.Generation)
	}
	return fmt.Sprintf("New signing key (generation %d). Links issued before keep working until they expire, at the latest %s.\n",
		k.Generation, k.PreviousUntil.In(loc).Format("2 Jan 15:04 MST"))
}

func uploadsCommand() *cobra.Command {
	return &cobra.Command{Use: "uploads", Aliases: []string{"storage"}, Short: "Add files to an app's storage, see them, and sign links to private ones"}
}

func uploadsLinkCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "link <path>... [--expires 1h]",
		Short: "Sign /.whisk/img/<id>?w=…, /.whisk/media/<id> or /.whisk/file/<id> so it opens without a sign-in until it expires",
		Args:  cobra.MinimumNArgs(1),
		RunE:  run,
	}
}

func uploadsRotateKeyCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "rotate-key [--now]",
		Short: "Give the app a new signing key; --now also stops every link already issued",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}
