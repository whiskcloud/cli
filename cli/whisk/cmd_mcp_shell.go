//purity:shell

package whisk

import (
	"io"

	"github.com/spf13/cobra"
)

func mcpCmd(s *session) *cobra.Command {
	c := mcpCommand(func(cmd *cobra.Command, args []string) error {
		all, _ := cmd.Flags().GetBool("all")
		list, _ := cmd.Flags().GetBool("list")
		server := newMCPServer(s.env, all)
		if list {
			return s.listMCP(server)
		}
		return server.serve(s.ctx, s.env.Stdin, s.env.Stdout)
	})
	c.Flags().Bool("list", false, "print the tools and resources instead of serving")
	c.Flags().Bool("all", false, "offer every command as a tool, not only the app commands")
	return c
}

func (s *session) listMCP(server *mcpServer) error {
	data, text := mcpListing(server.tools, server.resources)
	s.printer.Result(data, func(w io.Writer) {
		_, _ = io.WriteString(w, text)
	})
	return nil
}
