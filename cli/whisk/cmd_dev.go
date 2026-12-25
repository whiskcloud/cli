package whisk

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/manifest"
)

type devRun struct{ Down, Status, Commerce, Content bool }

func devNoCommandNote(args []string, as string) string {
	if len(args) != 0 {
		return ""
	}
	return fmt.Sprintf("dev: no app command after --; start the app yourself on port 8080 with the environment above, or run it under whisk dev: whisk dev --as %s -- <the app's start command, such as npm run dev>\n", orDash(as))
}

func devStubFault(err error, port int) error {
	switch {
	case strings.HasPrefix(err.Error(), "MIGRATE_FAILED"):
		return output.New("MIGRATE_FAILED", err.Error(), "Fix the migration and run whisk dev again; the database keeps its state.", nil)
	case strings.Contains(err.Error(), "address already in use"):
		return output.New("INVALID_REQUEST", err.Error(), fmt.Sprintf("Pass --port with a free port; the api and internal listeners use the next two (%d and %d are in use or taken).", port+1, port+2), map[string]any{"port": port})
	}
	return err
}

func dockerMissing(err error) error {
	return output.New("LOCAL_DOCKER_UNAVAILABLE", err.Error(), "Install Docker Desktop or Docker Engine with the compose plugin and start it, then run whisk dev again; or run the app under whisk-stub with your own Postgres. Retrying without Docker will not help.", nil)
}

func devStackFault(err error) error {
	return output.New("DEV_STACK_FAILED", err.Error(), "Check that Docker is running and the ports in .whisk/dev/compose.yaml are free, then run whisk dev again; whisk dev --down resets the stack.", nil)
}

func devCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "dev [flags] [-- <app command>]",
		Short: "Run the app locally the way the platform would",
		Long: `Starts Postgres, PgBouncer and the Inngest dev server (plus Valkey and object storage when the
manifest declares kv or storage) with Docker Compose in .whisk/dev/, then runs the contract's stub:
an edge on localhost:<port> that injects the identity headers for --as, honours the manifest's
public routes, and serves the queue, approvals and webhook ingress locally. The app command after
-- is run with the production environment (WHISK_DEV=1 added); without one, the app is expected
on port 8080 and the environment is printed. Secrets come from .whisk/dev/secrets.env. Needs Docker
with the compose plugin.

  whisk dev --as ana@acme.example --roles owner -- npm run dev        (TypeScript template)
  uv run whisk dev --as ana@acme.example --roles owner -- uvicorn app.main:app --port 8080   (Python)
  whisk dev --as ana@acme.example --roles owner -- go run .           (Go)`,
		Args: cobra.ArbitraryArgs,
		RunE: run,
	}
}

type devIdentity = struct {
	As, Name, Audience string
	Groups, Roles      []string
}

func devRunOf(down, status bool, m manifest.Manifest) devRun {
	serves := !down && !status
	return devRun{Down: down, Status: status, Commerce: serves && m.Commerce == "medusa", Content: serves && m.Content == "payload"}
}
