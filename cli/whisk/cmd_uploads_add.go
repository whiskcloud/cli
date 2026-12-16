package whisk

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/mimetypes"
)

const maxUploadBytes = 5 << 30

const scanMaxBytes = 100 << 20

var uploadPoll = 5 * time.Second

var uploadRetry = 2 * time.Second

func uploadsAddCmd(s *session) *cobra.Command {
	var public, wait, keepPaths, transcode bool
	var contentType, sitePath string
	c := &cobra.Command{
		Use:   "add <file|folder>... [--public] [--keep-paths | --path <path>] [--content-type <type>] [--transcode-locally] [--wait]",
		Short: "Upload files from this computer to the app's storage, up to 5 GB each",
		Long: `Uploads files from this computer into the app's storage, the way a visitor's upload through the
app arrives: straight to the store, then virus-scanned, and video and audio converted for every
browser. Each prints its id and the address it shows or plays at. Put a video in a page with
<whisk-video media="<id>">, a picture with <img src="/.whisk/img/<id>?w=800">, and link any other
file, such as a PDF, at /.whisk/file/<id>.

Uploads are private (people signed in to the app) unless --public (anyone, embeddable, such as a
product video on a website).

--keep-paths gives each file a path on the app's site: every file in a folder given keeps its
place under it, so whisk uploads add public/ --public --keep-paths makes public/posters/a.jpg
answer at /posters/a.jpg, whenever the app itself has nothing there. A website links its files
by those paths, and old links to them keep working. Uploading to a path again replaces the file
there once the new one is scanned; a file already at its path with the same size and visibility
is not sent again, so a run that stopped part way carries on. --path names the path of a single file. The type comes from the file's name and contents; --content-type
sets it for every file given. --wait follows each until its scan and conversion are done;
whisk uploads show <id> --wait does it later.

--transcode-locally makes the copies of each video or sound file on this computer, with the FFmpeg
installed here and the same settings Whisk's servers use, and sends them with it. Whisk checks
them and keeps them, so the file plays the same and nothing counts towards the month's
transcoding allowance. Copies that do not pass are made on Whisk's servers instead.

The virus scan reads files up to 100 MB. A larger file is stored without a scan (its status is
unscanned): the app can still use it, and a file that must be scanned is split into pieces under
100 MB before it is uploaded. With --json, only the JSON goes to stdout and the progress lines
are left out.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := uploadsToAdd(s.env.Dir, args, contentType, keepPaths, sitePath)
			if err != nil {
				return err
			}
			defer closeUploads(files)
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			visibility := "private"
			if public {
				visibility = "public"
			}
			log := s.env.Stderr
			if s.quiet || s.json {
				log = io.Discard
			}
			out, err := addAll(s, client, org, app, files, visibility, wait, transcode, log)
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "uploads": out}, func(w io.Writer) {
				for _, u := range out {
					printUpload(w, u)
				}
				for _, u := range out {
					if !uploadSettled(u) {
						fmt.Fprintf(w, "The scan and conversion run in the background; follow them with whisk uploads show %s --wait.\n", u.ID)
						break
					}
				}
			})
			return nil
		},
	}
	c.Flags().BoolVar(&public, "public", false, "anyone may see or play it, and other websites may embed it")
	c.Flags().BoolVar(&keepPaths, "keep-paths", false, "give each file a path on the site: its place under the folder given")
	c.Flags().StringVar(&sitePath, "path", "", "the path on the site of the one file given, such as /posters/install.jpg")
	c.MarkFlagsMutuallyExclusive("keep-paths", "path")
	c.Flags().StringVar(&contentType, "content-type", "", "the type of every file given, such as video/mp4 (default: from each file's name and contents)")
	c.Flags().BoolVar(&wait, "wait", false, "follow each upload until its scan and conversion are done")
	c.Flags().BoolVar(&transcode, "transcode-locally", false, "transcode video and sound here with FFmpeg, so it does not count towards the month's transcoding")
	return c
}

func addAll(s *session, client *api.Client, org, app string, files []uploadFile, visibility string, wait, transcode bool, log io.Writer) ([]api.Upload, error) {
	var held []api.Upload
	if anySitePath(files) {
		var err error
		if held, err = client.ListUploads(s.ctx, org, app); err != nil {
			return nil, wrap(err)
		}
	}
	out := make([]api.Upload, 0, len(files))
	for i := range files {
		if u, ok := alreadyThere(files[i], visibility, held); ok {
			fmt.Fprintf(log, "upload: %s is already at %s\n", files[i].name, u.Path)
			out = append(out, u)
			continue
		}
		u, err := addOne(s, client, org, app, &files[i], visibility, wait, transcode, log)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func anySitePath(files []uploadFile) bool {
	for _, f := range files {
		if f.sitePath != "" {
			return true
		}
	}
	return false
}

func alreadyThere(f uploadFile, visibility string, held []api.Upload) (api.Upload, bool) {
	if f.sitePath == "" {
		return api.Upload{}, false
	}
	for _, u := range held {
		if u.Path != f.sitePath {
			continue
		}
		whole := u.Status == apitypes.UploadClean || u.Status == apitypes.UploadUnscanned
		return u, whole && u.Bytes == f.size && string(u.Visibility) == visibility
	}
	return api.Upload{}, false
}

func closeUploads(files []uploadFile) {
	for _, f := range files {
		if f.file != nil {
			f.file.Close()
		}
	}
}

type uploadFile struct {
	file        *os.File
	path, name  string
	sitePath    string
	size        int64
	contentType string
	copies      map[string]string
}

type uploadTarget struct{ path, sitePath string }

type targetError struct{ path, why, fix string }

func uploadScanNote(f uploadFile, limit int64) string {
	if limit <= 0 {
		limit = scanMaxBytes
	}
	if f.size <= limit {
		return ""
	}
	return fmt.Sprintf("upload: %s is %s, over the %s the virus scan reads, so it is stored without a scan", f.name, sizeMB(f.size), sizeMB(limit))
}

func addUpload(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer) (api.Upload, error) {
	if f.size > partsFrom {
		return addInParts(s, client, org, app, f, visibility, log)
	}
	auth, err := client.AuthoriseUpload(s.ctx, org, app, f.name, f.contentType, visibility, f.size, false, copyNames(f.copies))
	if err != nil {
		return api.Upload{}, wrap(err)
	}
	if err := sendCopies(s, client, auth, f, log); err != nil {
		return api.Upload{}, err
	}
	if note := uploadScanNote(f, auth.ScanMaxBytes); note != "" {
		fmt.Fprintln(log, note)
	}
	quiet := s.quiet || s.json
	if !quiet {
		fmt.Fprintf(s.env.Stderr, "upload: %s (%s, %s)\n", f.name, f.contentType, sizeMB(f.size))
	}
	if err := client.PostUpload(s.ctx, auth, f.name, f.contentType, f.file, f.size, uploadProgress(s.env.Stderr, f.size, quiet)); err != nil {
		return api.Upload{}, output.New("PLATFORM_UNAVAILABLE", f.name+" did not upload: "+err.Error()+".",
			"Run the same whisk uploads add again; the file was not stored.", map[string]any{"file": f.path, "upload": auth.ID})
	}
	u, err := api.Call(s.ctx, client, endpoints.GetUpload, org, app, auth.ID)
	if err != nil {
		return api.Upload{}, wrap(err)
	}
	return u, nil
}

func uploadsListCmd(s *session) *cobra.Command {
	var envName string
	list := &cobra.Command{
		Use:   "list [--env production|preview:<branch>]",
		Short: "The app's uploads, newest first: scan, conversion and where each shows or plays",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			list, err := client.ListEnvUploads(s.ctx, org, app, envName)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "uploads": list}, func(w io.Writer) {
				switch {
				case len(list) == 0 && envName != "":
					fmt.Fprintf(w, "No uploads in %s yet.\n", envName)
				case len(list) == 0:
					fmt.Fprintln(w, "No uploads yet. Add one with whisk uploads add <file>.")
				}
				for _, u := range list {
					printUpload(w, u)
				}
			})
			return nil
		},
	}
	list.Flags().StringVar(&envName, "env", "", "only the uploads in this environment's files: production or preview:<branch> (default all)")
	return list
}

func uploadSettled(u api.Upload) bool {
	switch u.Status {
	case "infected":
		return true
	case "clean", "unscanned":
		if u.Media == nil {
			return true
		}
		switch u.Media.Status {
		case "ready", "failed", "held":
			return true
		case apitypes.MediaPending, apitypes.MediaConverting:
		}
	case apitypes.UploadAuthorised, apitypes.UploadMissing:
	}
	return false
}

func uploadStage(u api.Upload) string {
	stage := map[string]string{
		"authorised": "waiting for its scan", "missing": "waiting for the file to arrive",
		"clean": "scanned", "unscanned": "stored without a virus scan", "infected": "quarantined",
	}[string(u.Status)]
	if stage == "" {
		stage = string(u.Status)
	}
	if u.Media != nil && u.Status != "infected" {
		stage += ", " + map[string]string{
			"pending": "conversion queued", "converting": "converting", "ready": "ready to play",
			"failed": "conversion failed", "held": "conversion held until the month turns",
		}[string(u.Media.Status)]
	}
	return strings.TrimSuffix(stage, ", ")
}

func uploadQuarantined(u api.Upload) error {
	why := u.Detail
	if why == "" {
		why = "a virus scanner flagged it"
	}
	return output.New("OBJECT_QUARANTINED", u.Filename+" was quarantined: "+why+".",
		"Check the file on this computer with a virus scanner, then upload a clean copy.",
		map[string]any{"upload": u.ID, "key": u.Key})
}

func uploadType(name string, head []byte) string {
	if t := mimetypes.ByName(name); t != "" {
		return t
	}
	return http.DetectContentType(head)
}

func sizeMB(n int64) string {
	mb := float64(n) / (1 << 20)
	if mb >= 1000 {
		return fmt.Sprintf("%.1f GB", mb/1024)
	}
	if mb < 1 {
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
	return fmt.Sprintf("%.0f MB", mb)
}

func firstOf(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

type followTick struct {
	Stage string
	Line  string
	Say   bool
	Done  bool
}

func uploadFollowStep(id string, u api.Upload, last string) followTick {
	stage := uploadStage(u)
	return followTick{Stage: stage, Line: "upload: " + id + " is " + stage + "\n", Say: stage != last, Done: uploadSettled(u)}
}

func followWanted(wait bool, u api.Upload) bool {
	return wait && !uploadSettled(u)
}

func quarantineOf(u api.Upload) error {
	if u.Status == "infected" {
		return uploadQuarantined(u)
	}
	return nil
}

func errCodeOf(err error) string {
	var e *output.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func resendPlan(code string, attempt int, size, limit int64, unit time.Duration) (bool, time.Duration) {
	again := code == "PLATFORM_UNAVAILABLE" && attempt < 3 && size <= limit
	return again, time.Duration(attempt) * unit
}

func localCopies(transcode bool, contentType string) bool {
	return transcode && isMediaType(contentType)
}

func uploadOpenError(path string, err error) *output.Error {
	return output.New("INVALID_REQUEST", "Cannot upload "+path+": "+err.Error()+".", "Pass the path of a file on this computer.", map[string]any{"file": path})
}

func uploadRefusal(t *targetError) *output.Error {
	return output.New("INVALID_REQUEST", "Cannot upload "+t.path+": "+t.why+".", t.fix, map[string]any{"file": t.path})
}

func checkUploadable(path string, isDir bool, size int64, statErr error) *targetError {
	switch {
	case statErr != nil:
		return &targetError{path, statErr.Error(), "Pass the path of a file on this computer."}
	case isDir:
		return &targetError{path, "it is a folder", "Pass each file in it, such as whisk uploads add media/*.mp4, or the folder with --keep-paths to give each file its path on the site."}
	case size == 0:
		return &targetError{path, "it is empty", "Pass a file with something in it."}
	case size > maxUploadBytes:
		return &targetError{path, fmt.Sprintf("it is %s and one upload may be at most 5 GB", sizeMB(size)),
			"Make the file smaller, such as a video exported at a lower bitrate, then upload that."}
	}
	return nil
}

func pathArgsRefusal(nargs int, sitePath string) *output.Error {
	if sitePath != "" && nargs != 1 {
		return output.New("INVALID_REQUEST", "--path names the path of one file.",
			"Pass one file with --path, or a folder with --keep-paths to keep each file's place under it.", nil)
	}
	return nil
}

func pathTargetRefusal(args []string, sitePath string, files []uploadFile) *output.Error {
	if sitePath != "" && (len(files) != 1 || files[0].file == nil) {
		return output.New("INVALID_REQUEST", "--path names the path of one file, and "+args[0]+" is a folder.",
			"Pass one file with --path, or the folder with --keep-paths.", nil)
	}
	return nil
}

func withSitePath(files []uploadFile, sitePath string) []uploadFile {
	if sitePath == "" {
		return files
	}
	return lo.Map(files, func(f uploadFile, _ int) uploadFile {
		f.sitePath = sitePath
		return f
	})
}

func withCopies(f uploadFile, copies map[string]string) uploadFile {
	return uploadFile{file: f.file, path: f.path, name: f.name, sitePath: f.sitePath, size: f.size, contentType: f.contentType, copies: copies}
}

func withFile(f uploadFile, file *os.File) uploadFile {
	return uploadFile{file: file, path: f.path, name: f.name, sitePath: f.sitePath, size: f.size, contentType: f.contentType, copies: f.copies}
}

func typeOfUpload(given, detected string) string {
	if given != "" {
		return given
	}
	return detected
}

func uploadFileOf(file *os.File, path string, size int64, contentType string, sitePath string, folder bool) uploadFile {
	held := file
	if folder {
		held = nil
	}
	return uploadFile{file: held, path: path, name: filepath.Base(path), size: size, contentType: contentType, sitePath: sitePath}
}

type argFacts struct {
	path    string
	isDir   bool
	rels    []string
	walkErr error
}

type walkStep struct{ Descend, Keep bool }

func walkAction(name string, isDir, regular bool) walkStep {
	hidden := strings.HasPrefix(name, ".")
	return walkStep{Descend: !hidden && isDir, Keep: !hidden && regular}
}

type walkResult struct {
	rels []string
	err  error
}

func joinWalks(results []walkResult) ([]string, error) {
	failed, bad := lo.Find(results, func(r walkResult) bool { return r.err != nil })
	if bad {
		return nil, failed.err
	}
	return lo.FlatMap(results, func(r walkResult, _ int) []string { return r.rels }), nil
}

func showText(u api.Upload) string {
	if u.URL != "" {
		return uploadText(u) + "  download (15 minutes): " + u.URL + "\n"
	}
	return uploadText(u)
}

func resolvePath(dir, path string) string {
	if !filepath.IsAbs(path) && dir != "" {
		return filepath.Join(dir, path)
	}
	return path
}

func wantsWalk(isDir, keepPaths bool) bool {
	return isDir && keepPaths
}

func plainTarget(path string, keepPaths bool) uploadTarget {
	if keepPaths {
		return uploadTarget{path, "/" + filepath.Base(path)}
	}
	return uploadTarget{path, ""}
}

func uploadTargetsOf(keepPaths bool, facts []argFacts) ([]uploadTarget, bool, *targetError) {
	each := []uploadTarget{}
	folder := false
	for _, a := range facts {
		if !wantsWalk(a.isDir, keepPaths) {
			each = append(each, plainTarget(a.path, keepPaths))
			continue
		}
		if a.walkErr != nil {
			return nil, false, &targetError{a.path, a.walkErr.Error(), "Pass a folder this computer can read."}
		}
		if len(a.rels) == 0 {
			return nil, false, &targetError{a.path, "it holds no files", "Pass a folder with the files to upload in it."}
		}
		folder = true
		each = append(each, lo.Map(a.rels, func(rel string, _ int) uploadTarget {
			return uploadTarget{filepath.Join(a.path, rel), "/" + filepath.ToSlash(rel)}
		})...)
	}
	return each, folder, nil
}

func uploadText(u api.Upload) string {
	live := u.Status != "infected"
	lines := []string{fmt.Sprintf("%s  %s  %s  %s  %s", u.ID, u.Filename, u.Visibility, sizeMB(u.Bytes), uploadStage(u))}
	if u.Detail != "" {
		lines = append(lines, "  "+u.Detail)
	}
	if m := u.Media; m != nil && live {
		if m.Detail != "" {
			lines = append(lines, "  "+m.Detail)
		}
		lines = append(lines, "  plays at "+firstOf(m.URL, m.Path))
		if m.HTML != "" {
			lines = append(lines, "  "+m.HTML)
		}
	}
	if im := u.Image; im != nil && live {
		if im.Detail != "" {
			lines = append(lines, "  "+im.Detail)
		} else {
			lines = append(lines, "  shows at "+firstOf(im.URL, im.Path)+"?w=800")
		}
	}
	if u.Media == nil && u.Image == nil && live && firstOf(u.FileURL, u.FilePath) != "" {
		lines = append(lines, "  opens at "+firstOf(u.FileURL, u.FilePath))
	}
	if u.Path != "" && live {
		lines = append(lines, "  on the site at "+u.Path)
	}
	return strings.Join(lines, "\n") + "\n"
}

func uploadsShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id> [--wait]",
		Short: "One upload: its scan, its conversion and where it shows or plays",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}
