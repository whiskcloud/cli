package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
)

func mcpListing(tools []mcpTool, resources []mcpResource) (map[string]any, string) {
	names := lo.Map(tools, func(t mcpTool, _ int) string { return t.Name })
	uris := lo.Map(resources, func(r mcpResource, _ int) string { return r.URI })
	lines := func(label string, items []string) string {
		return strings.Join(lo.Map(items, func(item string, _ int) string { return label + item + "\n" }), "")
	}
	text := fmt.Sprintf("MCP %s: %d tools, %d resources\n", mcpProtocolVersion, len(names), len(uris)) + lines("  tool     ", names) + lines("  resource ", uris)
	return map[string]any{"protocol": mcpProtocolVersion, "tools": names, "resources": uris}, text
}

func mcpCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp [--list] [--all]",
		Short: "Serve the contract as MCP resources and the app commands as MCP tools, over stdio",
		Long: `Runs an MCP server on stdin and stdout (JSON-RPC 2.0, one message per line, protocol
2025-06-18) for agents that prefer it to a shell: the contract documents and every error code
are resources, and the commands that build, deploy and mend an app are tools that run with
--json. --all offers every whisk command as a tool; a model chooses better from the short list,
and the shell has the rest. Point a client at "whisk mcp" as a stdio server. Nothing else is
written to stdout while it runs.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}
