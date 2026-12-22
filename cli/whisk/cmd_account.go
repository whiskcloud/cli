package whisk

import (
	"cmp"
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func exportFileName(exportedAt time.Time) string {
	if exportedAt.IsZero() {
		return "whisk-account-export.json"
	}
	return "whisk-account-" + exportedAt.UTC().Format(time.DateOnly) + ".json"
}

func exportPath(out, dir string, exportedAt time.Time) string {
	path := cmp.Or(out, exportFileName(exportedAt))
	if !filepath.IsAbs(path) && dir != "" {
		return filepath.Join(dir, path)
	}
	return path
}

func accountSaved(path string, data api.AccountExport) (map[string]any, string) {
	return map[string]any{"file": path, "exported_at": data.ExportedAt, "memberships": len(data.Memberships), "sessions": len(data.Sessions), "audit": len(data.Audit)},
		fmt.Sprintf("Saved your data to %s: %d businesses, %d sign-ins, %d audit entries.\n", path, len(data.Memberships), len(data.Sessions), len(data.Audit))
}

func accountCommand() *cobra.Command {
	return &cobra.Command{Use: "account", Short: "Your own account: download your data, or delete it"}
}

func accountExportCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "export [--out file]",
		Short: "Save everything Whisk keeps about you as a JSON file",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func accountDeleteCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "delete --yes",
		Short: "Delete your account: you leave every business and your sign-ins and tokens end",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}
