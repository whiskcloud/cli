//purity:shell

package whisk

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/contract/endpoints"
)

func accountCmd(s *session) *cobra.Command {
	account := accountCommand()
	account.AddCommand(accountExportCmd(s), accountDeleteCmd(s))
	return account
}

func accountExportCmd(s *session) *cobra.Command {
	export := accountExportCommand(func(cmd *cobra.Command, args []string) error {
		out, _ := cmd.Flags().GetString("out")
		return s.exportAccount(out)
	})
	export.Flags().String("out", "", "file to write (default whisk-account-<date>.json here)")
	return export
}

func (s *session) exportAccount(out string) error {
	client, _, err := s.client()
	if err != nil {
		return err
	}
	data, raw, err := client.ExportAccount(s.ctx)
	if err != nil {
		return wrap(err)
	}
	path := exportPath(out, s.env.Dir, data.ExportedAt)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return err
	}
	if err := safefile.WriteFile(path, slices.Concat(pretty.Bytes(), []byte{'\n'}), 0o600); err != nil {
		return output.New("INVALID_REQUEST", "Could not write "+path+": "+err.Error()+".", "Pass --out with a file in a folder you can write to.", nil)
	}
	saved, line := accountSaved(path, data)
	s.printer.Result(saved, func(w io.Writer) {
		_, _ = io.WriteString(w, line)
	})
	return nil
}

func accountDeleteCmd(s *session) *cobra.Command {
	del := accountDeleteCommand(func(cmd *cobra.Command, args []string) error {
		yes, _ := cmd.Flags().GetBool("yes")
		if !yes {
			return output.New("NEEDS_HUMAN", "Deleting your account signs you out everywhere, takes you out of every business and ends every agent token, this one included. It cannot be undone.", "Run again with --yes once you, the person, have decided.", nil)
		}
		client, _, err := s.client()
		if err != nil {
			return err
		}
		if err := api.Exec(s.ctx, client, endpoints.DeleteMe); err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"deleted": true}, func(w io.Writer) {
			fmt.Fprintln(w, "Your account is deleted. This computer's token no longer works; whisk logout clears it.")
		})
		return nil
	})
	del.Flags().Bool("yes", false, "you, the person, have decided")
	return del
}
