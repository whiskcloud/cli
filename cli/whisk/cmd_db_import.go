package whisk

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

const dumpMagic = "PGDMP"

func dbImportCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "import <dump file> [--swap] [--wait]",
		Short: "Load a pg_dump of another database into the app's database, beside it or swapped in",
		Long: `Loads a dump of the database an app is moving from. Make it with pg_dump -Fc (custom format) from
PostgreSQL 18 or older; a plain SQL dump is refused. The file is uploaded with this sign-in and
loaded into a fresh database beside the live one, named in the result, so the data can be
checked first with whisk db query --database <name>. With --swap the loaded database becomes
the live one and the previous one is kept for 7 days. Owners and grants in the dump are left
out: everything belongs to the app. The uploaded file is removed once it is loaded. Audited.

The load runs in the background and prints its id. --wait follows it until it is done or
failed; whisk restore show <id> reads it later.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func dumpPath(dir, path string) string {
	if !filepath.IsAbs(path) && dir != "" {
		return filepath.Join(dir, path)
	}
	return path
}

func dumpNotUploaded(id string, err error) error {
	return output.New("PLATFORM_UNAVAILABLE", "The dump did not upload: "+err.Error()+".",
		"Run the same whisk db import again; nothing was loaded and the live database is untouched.", map[string]any{"import": id})
}

func importBlocks(r api.Restore) []reportBlock {
	if !restoreEnded(r.Status) {
		return []reportBlock{{Text: restoreText(r)}, {Text: fmt.Sprintf("It loads in the background; follow it with whisk restore show %s --wait.", r.ID)}}
	}
	return []reportBlock{{Text: restoreText(r)}}
}

func dumpOpenError(path string, err error) error {
	return output.New("INVALID_REQUEST", "Cannot read "+path+": "+err.Error()+".", "Pass the path of a pg_dump -Fc file.", nil)
}

func dumpProblem(info os.FileInfo, statErr, readErr error, head []byte, seekErr error) error {
	isDir := statErr == nil && info.IsDir()
	return firstNonNil(
		lo.Ternary(isDir, fmt.Errorf("it is a directory"), statErr),
		lo.Ternary(isDir, nil, readErr),
		lo.Ternary(string(head) != dumpMagic, fmt.Errorf("it is not a pg_dump custom-format archive"), nil),
		seekErr,
	)
}

func firstNonNil(errs ...error) error {
	found, _ := lo.Find(errs, func(e error) bool { return e != nil })
	return found
}

func dumpError(path string, problem error) error {
	return output.New("INVALID_REQUEST", "Cannot import "+path+": "+problem.Error()+".",
		"Make the dump in custom format: pg_dump -Fc --no-owner --no-acl -f app.dump \"$OLD_DATABASE_URL\", then whisk db import app.dump.", map[string]any{"file": path})
}

func dumpSize(info os.FileInfo) int64 {
	return lo.TernaryF(info == nil, func() int64 { return 0 }, func() int64 { return info.Size() })
}

type progress struct {
	say  bool
	pct  int64
	next int64
}

func progressStep(sent, size, next int64, quiet bool) progress {
	if quiet || size == 0 {
		return progress{next: next}
	}
	if pct := sent * 100 / size; pct >= next {
		return progress{say: true, pct: pct, next: pct/10*10 + 10}
	}
	return progress{next: next}
}
