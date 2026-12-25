//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/over"
)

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
		log := s.uploadLog()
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
	head, _ := io.ReadAll(io.LimitReader(f, 512))
	_, err := f.Seek(0, io.SeekStart)
	return head, err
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
	return joinWalks(lo.Map(entries, func(e os.DirEntry, _ int) walkResult { return walkEntry(root, rel, e) }))
}

func walkEntry(root, folder string, e os.DirEntry) walkResult {
	rel := filepath.Join(folder, e.Name())
	step := walkAction(e.Name(), e.IsDir(), e.Type().IsRegular())
	if step.Descend {
		rels, err := walkFolder(root, rel)
		return walkResult{rels: rels, err: err}
	}
	if step.Keep {
		return walkResult{rels: []string{rel}}
	}
	return walkResult{}
}

func uploadsAddCmd(s *session) *cobra.Command {
	c := uploadsAddCommand(func(cmd *cobra.Command, args []string) error {
		return s.addUploads(cmd.Flags(), args)
	})
	c.Flags().Bool("public", false, "anyone may see or play it, and other websites may embed it")
	c.Flags().Bool("keep-paths", false, "give each file a path on the site: its place under the folder given")
	c.Flags().String("path", "", "the path on the site of the one file given, such as /posters/install.jpg")
	c.MarkFlagsMutuallyExclusive("keep-paths", "path")
	c.Flags().String("content-type", "", "the type of every file given, such as video/mp4 (default: from each file's name and contents)")
	c.Flags().Bool("wait", false, "follow each upload until its scan and conversion are done")
	c.Flags().Bool("transcode-locally", false, "transcode video and sound here with FFmpeg, so it does not count towards the month's transcoding")
	return c
}

func (s *session) addUploads(flags *pflag.FlagSet, args []string) error {
	contentType, _ := flags.GetString("content-type")
	sitePath, _ := flags.GetString("path")
	public, _ := flags.GetBool("public")
	keepPaths, _ := flags.GetBool("keep-paths")
	wait, _ := flags.GetBool("wait")
	transcode, _ := flags.GetBool("transcode-locally")
	files, err := uploadsToAdd(s.env.Dir, args, contentType, keepPaths, sitePath)
	if err != nil {
		return err
	}
	defer closeUploads(files)
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	log := s.uploadLog()
	out, err := addAll(s, client, org, app, files, visibilityOf(public), wait, transcode, log)
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "uploads": out}, func(w io.Writer) {
		_, _ = io.WriteString(w, addedUploads(out))
	})
	return nil
}

type addedUpload struct {
	u   api.Upload
	err error
}

func addAll(s *session, client *api.Client, org, app string, files []uploadFile, visibility string, wait, transcode bool, log io.Writer) ([]api.Upload, error) {
	held, err := s.uploadsHeld(client, org, app, anySitePath(files))
	if err != nil {
		return nil, wrap(err)
	}
	added := over.Unfold(addingAll{}, func(st addingAll) (addedUpload, addingAll, bool) {
		ended := st.ended(len(files))
		if ended {
			return addedUpload{}, st, false
		}
		u, err := s.addUnlessThere(client, org, app, &files[st.at], held, visibility, wait, transcode, log)
		return addedUpload{u: u, err: err}, addingAll{at: st.at + 1, failed: err != nil}, true
	})
	return uploadsAdded(added)
}

func (s *session) uploadsHeld(client *api.Client, org, app string, wanted bool) ([]api.Upload, error) {
	if !wanted {
		return nil, nil
	}
	return client.ListUploads(s.ctx, org, app)
}

func (s *session) addUnlessThere(client *api.Client, org, app string, f *uploadFile, held []api.Upload, visibility string, wait, transcode bool, log io.Writer) (api.Upload, error) {
	u, there := alreadyThere(*f, visibility, held)
	if there {
		fmt.Fprintf(log, "upload: %s is already at %s\n", f.name, u.Path)
		return u, nil
	}
	return addOne(s, client, org, app, f, visibility, wait, transcode, log)
}

func closeUploads(files []uploadFile) {
	for _, f := range files {
		releaseFile(f.file)
	}
}

func addUpload(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer) (api.Upload, error) {
	if f.size > partsFrom {
		return addInParts(s, client, org, app, f, visibility, log)
	}
	return addWhole(s, client, org, app, f, visibility, log)
}

func addWhole(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer) (api.Upload, error) {
	auth, err := client.AuthoriseUpload(s.ctx, org, app, f.name, f.contentType, visibility, f.size, false, copyNames(f.copies))
	if err != nil {
		return api.Upload{}, wrap(err)
	}
	if err := sendCopies(s, client, auth, f, log); err != nil {
		return api.Upload{}, err
	}
	for _, note := range lo.Compact([]string{uploadScanNote(f, auth.ScanMaxBytes)}) {
		fmt.Fprintln(log, note)
	}
	quiet := s.quiet || s.json
	if !quiet {
		fmt.Fprintf(s.env.Stderr, "upload: %s (%s, %s)\n", f.name, f.contentType, sizeMB(f.size))
	}
	if err := client.PostUpload(s.ctx, auth, f.name, f.contentType, f.file, f.size, uploadProgress(s.env.Stderr, f.size, quiet)); err != nil {
		return api.Upload{}, uploadFailed(f, auth.ID, err)
	}
	u, err := api.Call(s.ctx, client, endpoints.GetUpload, org, app, auth.ID)
	if err != nil {
		return api.Upload{}, wrap(err)
	}
	return u, nil
}

func uploadsListCmd(s *session) *cobra.Command {
	list := uploadsListCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		envName, _ := cmd.Flags().GetString("env")
		list, err := client.ListEnvUploads(s.ctx, org, app, envName)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "uploads": list}, func(w io.Writer) {
			_, _ = io.WriteString(w, listedUploads(list, envName))
		})
		return nil
	})
	list.Flags().String("env", "", "only the uploads in this environment's files: production or preview:<branch> (default all)")
	return list
}

func uploadType(name string, head []byte) string {
	return typeByName(name, http.DetectContentType(head))
}
