//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func printUpload(w io.Writer, u api.Upload) {
	_, _ = io.WriteString(w, uploadText(u))
}

func uploadPause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func followUpload(ctx context.Context, client *api.Client, org, app, id string, log io.Writer, every time.Duration) (api.Upload, error) {
	return followFrom(ctx, client, org, app, id, log, every, "")
}

func followFrom(ctx context.Context, client *api.Client, org, app, id string, log io.Writer, every time.Duration, last string) (api.Upload, error) {
	u, err := api.Call(ctx, client, endpoints.GetUpload, org, app, id)
	if err != nil {
		return u, err
	}
	tick := uploadFollowStep(id, u, last)
	if tick.Say {
		_, _ = io.WriteString(log, tick.Line)
	}
	if tick.Done {
		return u, nil
	}
	if err := uploadPause(ctx, every); err != nil {
		return u, err
	}
	return followFrom(ctx, client, org, app, id, log, every, tick.Stage)
}

func followedIfWanted(s *session, client *api.Client, org, app string, wait bool, u api.Upload, log io.Writer) (api.Upload, error) {
	follow := followWanted(wait, u)
	if follow {
		return followUpload(s.ctx, client, org, app, u.ID, log, uploadPoll)
	}
	return u, nil
}

func uploadsShowCmd(s *session) *cobra.Command {
	c := uploadsShowCommand(func(cmd *cobra.Command, args []string) error {
		wait, _ := cmd.Flags().GetBool("wait")
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		first, err := api.Call(s.ctx, client, endpoints.GetUpload, org, app, args[0])
		if err != nil {
			return wrap(err)
		}
		log := s.env.Stderr
		if s.quiet || s.json {
			log = io.Discard
		}
		u, err := followedIfWanted(s, client, org, app, wait, first, log)
		if err != nil {
			return wrap(err)
		}
		if err := quarantineOf(u); err != nil {
			return err
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "upload": u}, func(w io.Writer) {
			_, _ = io.WriteString(w, showText(u))
		})
		return nil
	})
	c.Flags().Bool("wait", false, "follow the upload until its scan and conversion are done")
	return c
}

func uploadsToAdd(dir string, args []string, contentType string, keepPaths bool, sitePath string) ([]uploadFile, error) {
	if refusal := pathArgsRefusal(len(args), sitePath); refusal != nil {
		return nil, refusal
	}
	files, err := openUploads(dir, args, contentType, keepPaths)
	if err != nil {
		return nil, err
	}
	if refusal := pathTargetRefusal(args, sitePath, files); refusal != nil {
		closeUploads(files)
		return nil, refusal
	}
	return withSitePath(files, sitePath), nil
}

func localCopiesOf(s *session, f uploadFile, transcode bool, log io.Writer) (uploadFile, string, error) {
	want := localCopies(transcode, f.contentType)
	if want {
		copies, dir, err := transcodeHere(s.ctx, f, os.TempDir(), log)
		if err != nil {
			return f, "", err
		}
		return withCopies(f, copies), dir, nil
	}
	return f, "", nil
}

func openedUpload(f uploadFile) (uploadFile, error) {
	if f.file == nil {
		h, err := os.Open(f.path)
		if err != nil {
			return f, uploadOpenError(f.path, err)
		}
		return withFile(f, h), nil
	}
	return f, nil
}

func addResending(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer, attempt int) (api.Upload, error) {
	u, err := addUpload(s, client, org, app, f, visibility, log)
	again, delay := resendPlan(errCodeOf(err), attempt, f.size, partsFrom, uploadRetry)
	if !again {
		return u, err
	}
	if _, serr := f.file.Seek(0, io.SeekStart); serr != nil {
		return u, err
	}
	fmt.Fprintf(log, "upload: the store did not take %s; sending it again\n", f.name)
	if perr := uploadPause(s.ctx, delay); perr != nil {
		return u, perr
	}
	return addResending(s, client, org, app, f, visibility, log, attempt+1)
}

func atSitePath(s *session, client *api.Client, org, app string, f uploadFile, u api.Upload) (api.Upload, error) {
	sited := f.sitePath != ""
	if sited {
		p := f.sitePath
		patched, err := api.Send(s.ctx, client, endpoints.PatchUpload, apitypes.PatchUploadRequest{Path: &p}, org, app, u.ID)
		return patched, wrap(err)
	}
	return u, nil
}

func addOne(s *session, client *api.Client, org, app string, given *uploadFile, visibility string, wait, transcode bool, log io.Writer) (api.Upload, error) {
	copied, dir, err := localCopiesOf(s, *given, transcode, log)
	if err != nil {
		return api.Upload{}, err
	}
	defer os.RemoveAll(dir)
	f, err := openedUpload(copied)
	if err != nil {
		return api.Upload{}, err
	}
	sent, err := addResending(s, client, org, app, f, visibility, log, 1)
	f.file.Close()
	if err != nil {
		return api.Upload{}, err
	}
	placed, err := atSitePath(s, client, org, app, f, sent)
	if err != nil {
		return api.Upload{}, err
	}
	u, err := followedIfWanted(s, client, org, app, wait, placed, log)
	if err != nil {
		return api.Upload{}, wrap(err)
	}
	if err := quarantineOf(u); err != nil {
		return api.Upload{}, err
	}
	return u, nil
}

func fileFacts(path string) (*os.File, bool, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return f, false, 0, err
	}
	return f, info.IsDir(), info.Size(), nil
}

func fileHead(f *os.File) ([]byte, error) {
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	_, err := f.Seek(0, io.SeekStart)
	return head[:n], err
}

func releaseFile(f *os.File) {
	if f != nil {
		f.Close()
	}
}

func openUploads(dir string, args []string, contentType string, keepPaths bool) ([]uploadFile, error) {
	each, folder, terr := uploadTargets(dir, args, keepPaths)
	if terr != nil {
		return nil, uploadRefusal(terr)
	}
	files := []uploadFile{}
	for _, w := range each {
		f, isDir, size, err := fileFacts(w.path)
		if bad := checkUploadable(w.path, isDir, size, err); bad != nil {
			releaseFile(f)
			closeUploads(files)
			return nil, uploadRefusal(bad)
		}
		head, err := fileHead(f)
		if err != nil {
			releaseFile(f)
			closeUploads(files)
			return nil, uploadRefusal(&targetError{w.path, err.Error(), "Pass the path of a file on this computer."})
		}
		u := uploadFileOf(f, w.path, size, typeOfUpload(contentType, uploadType(filepath.Base(w.path), head)), w.sitePath, folder)
		if folder {
			f.Close()
		}
		files = append(files, u)
	}
	return files, nil
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func readArg(dir, arg string, keepPaths bool) argFacts {
	path := resolvePath(dir, arg)
	isDir := isDirectory(path)
	walk := wantsWalk(isDir, keepPaths)
	if walk {
		rels, err := folderFiles(path)
		return argFacts{path: path, isDir: isDir, rels: rels, walkErr: err}
	}
	return argFacts{path: path, isDir: isDir}
}

func uploadTargets(dir string, args []string, keepPaths bool) ([]uploadTarget, bool, *targetError) {
	facts := lo.Map(args, func(arg string, _ int) argFacts { return readArg(dir, arg, keepPaths) })
	return uploadTargetsOf(keepPaths, facts)
}

func folderFiles(root string) ([]string, error) {
	return walkFolder(root, ".")
}

func walkFolder(root, rel string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	return joinWalks(lo.Map(entries, func(e os.DirEntry, _ int) walkResult {
		step := walkAction(e.Name(), e.IsDir(), e.Type().IsRegular())
		return walkEntry(root, filepath.Join(rel, e.Name()), step)
	}))
}

func walkEntry(root, rel string, step walkStep) walkResult {
	if step.Descend {
		rels, err := walkFolder(root, rel)
		return walkResult{rels: rels, err: err}
	}
	if step.Keep {
		return walkResult{rels: []string{rel}}
	}
	return walkResult{}
}
