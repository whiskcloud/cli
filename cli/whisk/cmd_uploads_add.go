package whisk

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/mimetypes"
)

const maxUploadBytes = 5 << 30

const scanMaxBytes = 100 << 20

var uploadPoll = 5 * time.Second

var uploadRetry = 2 * time.Second

func anySitePath(files []uploadFile) bool {
	return slices.ContainsFunc(files, func(f uploadFile) bool { return f.sitePath != "" })
}

func alreadyThere(f uploadFile, visibility string, held []api.Upload) (api.Upload, bool) {
	if f.sitePath == "" {
		return api.Upload{}, false
	}
	u, found := lo.Find(held, func(u api.Upload) bool { return u.Path == f.sitePath })
	if !found {
		return api.Upload{}, false
	}
	whole := u.Status == apitypes.UploadClean || u.Status == apitypes.UploadUnscanned
	return u, whole && u.Bytes == f.size && string(u.Visibility) == visibility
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
	read := lo.Ternary(limit <= 0, scanMaxBytes, limit)
	if f.size <= read {
		return ""
	}
	return fmt.Sprintf("upload: %s is %s, over the %s the virus scan reads, so it is stored without a scan", f.name, sizeMB(f.size), sizeMB(read))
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
	stage := lo.CoalesceOrEmpty(map[string]string{
		"authorised": "waiting for its scan", "missing": "waiting for the file to arrive",
		"clean": "scanned", "unscanned": "stored without a virus scan", "infected": "quarantined",
	}[string(u.Status)], string(u.Status))
	return strings.TrimSuffix(stage+conversionNote(u), ", ")
}

func conversionNote(u api.Upload) string {
	if u.Media == nil || u.Status == "infected" {
		return ""
	}
	return ", " + map[string]string{
		"pending": "conversion queued", "converting": "converting", "ready": "ready to play",
		"failed": "conversion failed", "held": "conversion held until the month turns",
	}[string(u.Media.Status)]
}

func uploadQuarantined(u api.Upload) error {
	why := lo.CoalesceOrEmpty(u.Detail, "a virus scanner flagged it")
	return output.New("OBJECT_QUARANTINED", u.Filename+" was quarantined: "+why+".",
		"Check the file on this computer with a virus scanner, then upload a clean copy.",
		map[string]any{"upload": u.ID, "key": u.Key})
}

func typeByName(name, sniffed string) string {
	return lo.CoalesceOrEmpty(mimetypes.ByName(name), sniffed)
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
	return lo.Map(files, func(f uploadFile, _ int) uploadFile { return sitedAt(f, sitePath) })
}

func sitedAt(f uploadFile, sitePath string) uploadFile {
	return uploadFile{file: f.file, path: f.path, name: f.name, sitePath: sitePath, size: f.size, contentType: f.contentType, copies: f.copies}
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
	held := lo.Ternary(folder, nil, file)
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

type argTargets struct {
	targets []uploadTarget
	walked  bool
	refused *targetError
}

func argTargetsOf(keepPaths bool, a argFacts) argTargets {
	if !wantsWalk(a.isDir, keepPaths) {
		return argTargets{targets: []uploadTarget{plainTarget(a.path, keepPaths)}}
	}
	if a.walkErr != nil {
		return argTargets{refused: &targetError{a.path, a.walkErr.Error(), "Pass a folder this computer can read."}}
	}
	if len(a.rels) == 0 {
		return argTargets{refused: &targetError{a.path, "it holds no files", "Pass a folder with the files to upload in it."}}
	}
	return argTargets{walked: true, targets: lo.Map(a.rels, func(rel string, _ int) uploadTarget {
		return uploadTarget{filepath.Join(a.path, rel), "/" + filepath.ToSlash(rel)}
	})}
}

func uploadTargetsOf(keepPaths bool, facts []argFacts) ([]uploadTarget, bool, *targetError) {
	each := lo.Map(facts, func(a argFacts, _ int) argTargets { return argTargetsOf(keepPaths, a) })
	if bad, found := lo.Find(each, func(t argTargets) bool { return t.refused != nil }); found {
		return nil, false, bad.refused
	}
	folder := slices.ContainsFunc(each, func(t argTargets) bool { return t.walked })
	return lo.FlatMap(each, func(t argTargets, _ int) []uploadTarget { return t.targets }), folder, nil
}

func uploadText(u api.Upload) string {
	live := u.Status != "infected"
	head := fmt.Sprintf("%s  %s  %s  %s  %s", u.ID, u.Filename, u.Visibility, sizeMB(u.Bytes), uploadStage(u))
	lines := slices.Concat([]string{head}, lineIf("  "+u.Detail, u.Detail != ""), mediaLines(u.Media, live), imageLines(u.Image, live), placeLines(u, live))
	return strings.Join(lines, "\n") + "\n"
}

func lineIf(line string, wanted bool) []string {
	if wanted {
		return []string{line}
	}
	return nil
}

func mediaLines(m *apitypes.UploadMedia, live bool) []string {
	if m == nil || !live {
		return nil
	}
	return slices.Concat(lineIf("  "+m.Detail, m.Detail != ""), []string{"  plays at " + firstOf(m.URL, m.Path)}, lineIf("  "+m.HTML, m.HTML != ""))
}

func imageLines(im *apitypes.UploadImage, live bool) []string {
	if im == nil || !live {
		return nil
	}
	if im.Detail != "" {
		return []string{"  " + im.Detail}
	}
	return []string{"  shows at " + firstOf(im.URL, im.Path) + "?w=800"}
}

func placeLines(u api.Upload, live bool) []string {
	opens := firstOf(u.FileURL, u.FilePath)
	return slices.Concat(
		lineIf("  opens at "+opens, u.Media == nil && u.Image == nil && live && opens != ""),
		lineIf("  on the site at "+u.Path, u.Path != "" && live))
}

func uploadsShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id> [--wait]",
		Short: "One upload: its scan, its conversion and where it shows or plays",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func visibilityOf(public bool) string {
	if public {
		return "public"
	}
	return "private"
}

func listedUploads(list []api.Upload, environment string) string {
	switch {
	case len(list) == 0 && environment != "":
		return fmt.Sprintf("No uploads in %s yet.\n", environment)
	case len(list) == 0:
		return "No uploads yet. Add one with whisk uploads add <file>.\n"
	}
	return strings.Join(lo.Map(list, func(u api.Upload, _ int) string { return uploadText(u) }), "")
}

func addedUploads(out []api.Upload) string {
	text := strings.Join(lo.Map(out, func(u api.Upload, _ int) string { return uploadText(u) }), "")
	running, found := lo.Find(out, func(u api.Upload) bool { return !uploadSettled(u) })
	if !found {
		return text
	}
	return text + fmt.Sprintf("The scan and conversion run in the background; follow them with whisk uploads show %s --wait.\n", running.ID)
}

func uploadFailed(f uploadFile, id string, err error) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", f.name+" did not upload: "+err.Error()+".",
		"Run the same whisk uploads add again; the file was not stored.", map[string]any{"file": f.path, "upload": id})
}

func uploadsAdded(added []addedUpload) ([]api.Upload, error) {
	if failed, found := lo.Find(added, func(a addedUpload) bool { return a.err != nil }); found {
		return nil, failed.err
	}
	return lo.Map(added, func(a addedUpload, _ int) api.Upload { return a.u }), nil
}

func uploadsAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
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
		RunE: run,
	}
}

func uploadsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list [--env production|preview:<branch>]",
		Short: "The app's uploads, newest first: scan, conversion and where each shows or plays",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

type addingAll struct {
	at     int
	failed bool
}

func (a addingAll) ended(files int) bool {
	return a.failed || a.at == files
}

func (s *session) uploadLog() io.Writer {
	if s.quiet {
		return io.Discard
	}
	if s.json {
		return io.Discard
	}
	return s.env.Stderr
}
