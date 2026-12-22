//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
	"sync/atomic"

	"github.com/spf13/cobra"
)

func openDump(path string) (*os.File, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, dumpOpenError(path, err)
	}
	info, statErr := f.Stat()
	head := make([]byte, len(dumpMagic))
	_, readErr := io.ReadFull(f, head)
	_, seekErr := f.Seek(0, io.SeekStart)
	problem := dumpProblem(info, statErr, readErr, head, seekErr)
	if problem != nil {
		f.Close()
		return nil, 0, dumpError(path, problem)
	}
	return f, dumpSize(info), nil
}

func dbImportCmd(s *session) *cobra.Command {
	c := dbImportCommand(func(cmd *cobra.Command, args []string) error {
		swap, _ := cmd.Flags().GetBool("swap")
		wait, _ := cmd.Flags().GetBool("wait")
		return s.importDump(dumpPath(s.env.Dir, args[0]), swap, wait)
	})
	c.Flags().Bool("swap", false, "make the loaded database the live one, keeping the previous one for 7 days")
	c.Flags().Bool("wait", false, "follow the load until it is done or failed")
	return c
}

func (s *session) importDump(path string, swap, wait bool) error {
	f, size, err := openDump(path)
	if err != nil {
		return err
	}
	defer f.Close()
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	auth, err := client.AuthoriseImport(s.ctx, org, app, size)
	if err != nil {
		return wrap(err)
	}
	report := uploadProgress(s.env.Stderr, size, s.quiet || s.json)
	if err := client.UploadDump(s.ctx, auth, f, size, report); err != nil {
		return dumpNotUploaded(auth.ID, err)
	}
	started, startErr := client.ImportDatabase(s.ctx, org, app, auth.ID, swap)
	if startErr != nil {
		return wrap(startErr)
	}
	follow := wait && !restoreEnded(started.Status)
	r, followErr := s.followedRestore(follow, client, org, app, started)
	if followErr != nil {
		return wrap(followErr)
	}
	return s.restoreResult(org, app, r, importBlocks(r))
}

func uploadProgress(log io.Writer, size int64, quiet bool) func(int64) {
	var next atomic.Int64
	return func(sent int64) {
		p := progressStep(sent, size, next.Load(), quiet)
		if p.say {
			fmt.Fprintf(log, "upload: %d%% of %d MB\n", p.pct, (size+(1<<20)-1)>>20)
		}
		next.Store(p.next)
	}
}
