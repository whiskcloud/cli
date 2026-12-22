package whisk

import (
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"

	"github.com/spf13/cobra"
)

func uploadsSetCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "set <id> [--public | --private] [--path <path>] [--canonical <url>]",
		Short: "Make an upload public or private, give it a path on the site, or name its canonical address",
		Long: `Make an upload public or private, give it a path on the site, or name its canonical address.

--path is where the file answers on the app's site when the app has nothing there, such as
/posters/install.jpg, so a website links it by that path and old links keep working; --path ""
names none.

--canonical names the page or file search engines should credit, sent as
Link: <url>; rel="canonical" from /.whisk/file/<id>, such as the address a PDF had
on the old website. --canonical "" names none.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func changedString(changed bool, value string) *string {
	if changed {
		return &value
	}
	return nil
}

func patchUploadRequest(public, private bool, canonical, path *string, id string) (apitypes.PatchUploadRequest, *output.Error) {
	visibility := chosenVisibility(public, private)
	req := apitypes.PatchUploadRequest{Visibility: visibility, Canonical: canonical, Path: path}
	if visibility == "" && canonical == nil && path == nil {
		return req, &output.Error{Code: "INVALID_REQUEST", Message: "Nothing to change.",
			Fix: "Pass --public, --private, --path <path> or --canonical <url>, such as: whisk uploads set " + id + " --canonical https://example.com/spec-sheet.pdf"}
	}
	return req, nil
}

func chosenVisibility(public, private bool) string {
	switch {
	case public:
		return "public"
	case private:
		return "private"
	}
	return ""
}

func setText(u api.Upload) string {
	if u.Canonical != "" {
		return uploadText(u) + "  canonical " + u.Canonical + "\n"
	}
	return uploadText(u)
}
