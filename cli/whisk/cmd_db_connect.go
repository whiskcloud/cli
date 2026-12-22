package whisk

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func dbConnectCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "connect [--env production|preview:<branch>] [--port n]",
		Short: "Open a read-only tunnel to the database for psql or a GUI, for an hour; audited",
		Long: `Makes a read-only login of the environment's database, its own, and listens on 127.0.0.1 for
an hour: point psql, TablePlus or any Postgres tool at the string it prints. The tunnel carries
each connection to the platform over TLS. The login reads what the app reads and writes nothing,
and it and its sessions end when the hour does or when you press Ctrl-C. A database the app
shares with the business's other apps is read with whisk db query instead.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func tunnelPrivate(u api.DBURL) error {
	return output.New("DB_URL_PRIVATE", "The "+u.Environment+" database's address is inside the platform, so no tunnel reaches it from this machine.",
		"Use whisk db query \"<sql>\" for rows as JSON or whisk db schema for the tables; both run on the platform.",
		map[string]any{"environment": u.Environment})
}

func portTaken(port int) error {
	return output.New("INVALID_REQUEST", "Port "+strconv.Itoa(port)+" on 127.0.0.1 is taken.",
		"Pass --port with a free port, or --port 0 to take any.", map[string]any{"port": port})
}
