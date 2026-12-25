package whisk

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func TestFollowStep(t *testing.T) {
	media := func(s apitypes.MediaStatus) *apitypes.UploadMedia { return &apitypes.UploadMedia{Status: s} }
	for _, c := range []struct {
		name  string
		u     api.Upload
		last  string
		stage string
		say   bool
		done  bool
	}{
		{"first look says the stage", api.Upload{Status: "authorised"}, "", "waiting for its scan", true, false},
		{"the same stage is not said again", api.Upload{Status: "authorised"}, "waiting for its scan", "waiting for its scan", false, false},
		{"a new stage is said", api.Upload{Status: "missing"}, "waiting for its scan", "waiting for the file to arrive", true, false},
		{"converting goes on", api.Upload{Status: "clean", Media: media("converting")}, "scanned, conversion queued", "scanned, converting", true, false},
		{"unscanned and ready stops", api.Upload{Status: "unscanned", Media: media("ready")}, "", "stored without a virus scan, ready to play", true, true},
		{"settled and unchanged stops silently", api.Upload{Status: "clean"}, "scanned", "scanned", false, true},
		{"infected stops", api.Upload{Status: "infected", Media: media("pending")}, "scanned", "quarantined", true, true},
	} {
		got := uploadFollowStep("01UP", c.u, c.last)
		if got.Stage != c.stage || got.Say != c.say || got.Done != c.done || got.Line != "upload: 01UP is "+c.stage+"\n" {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestUploadStage(t *testing.T) {
	media := func(s apitypes.MediaStatus) *apitypes.UploadMedia { return &apitypes.UploadMedia{Status: s} }
	for _, c := range []struct {
		u    api.Upload
		want string
	}{
		{api.Upload{Status: "authorised"}, "waiting for its scan"},
		{api.Upload{Status: "unscanned", Media: media("ready")}, "stored without a virus scan, ready to play"},
		{api.Upload{Status: "clean", Media: media("ready")}, "scanned, ready to play"},
		{api.Upload{Status: "clean", Media: media("failed")}, "scanned, conversion failed"},
		{api.Upload{Status: "clean", Media: media("held")}, "scanned, conversion held until the month turns"},
		{api.Upload{Status: "infected", Media: media("pending")}, "quarantined"},
		{api.Upload{Status: "other"}, "other"},
	} {
		if got := uploadStage(c.u); got != c.want {
			t.Errorf("uploadStage(%s) = %q, want %q", c.u.Status, got, c.want)
		}
	}
}

func TestUploadScanNote(t *testing.T) {
	for _, c := range []struct {
		name  string
		f     uploadFile
		limit int64
		want  string
	}{
		{"default limit, over", uploadFile{name: "archive.tar", size: 180 << 20}, 0, "upload: archive.tar is 180 MB, over the 100 MB the virus scan reads, so it is stored without a scan"},
		{"default limit, at the limit", uploadFile{name: "small.jpg", size: scanMaxBytes}, 0, ""},
		{"default limit, under", uploadFile{name: "small.jpg", size: 1 << 20}, 0, ""},
		{"the server's limit, over", uploadFile{name: "big.jpg", size: 60 << 20}, 50 << 20, "upload: big.jpg is 60 MB, over the 50 MB the virus scan reads, so it is stored without a scan"},
		{"the server's limit, at", uploadFile{name: "big.jpg", size: 50 << 20}, 50 << 20, ""},
	} {
		if got := uploadScanNote(c.f, c.limit); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := scanNoteLine(uploadFile{name: "a", size: 1}, 0); got != "" {
		t.Errorf("no note should print nothing: %q", got)
	}
}

func TestUploadText(t *testing.T) {
	media := &apitypes.UploadMedia{Status: "pending", Path: "/.whisk/media/01UP", URL: "https://crm--acme.whisk.page/.whisk/media/01UP", HTML: `<whisk-video media="01UP"></whisk-video>`}
	for _, c := range []struct {
		name string
		u    api.Upload
		want string
	}{
		{"a public video", api.Upload{ID: "01UP", Filename: "hero.mp4", Visibility: "public", Bytes: 9, Status: "clean", Media: &apitypes.UploadMedia{Status: "ready", Path: media.Path, URL: media.URL, HTML: media.HTML}},
			"01UP  hero.mp4  public  1 KB  scanned, ready to play\n  plays at https://crm--acme.whisk.page/.whisk/media/01UP\n  <whisk-video media=\"01UP\"></whisk-video>\n"},
		{"a video's path when it has no address", api.Upload{ID: "01UP", Filename: "hero.mp4", Visibility: "private", Bytes: 9, Status: "authorised", Media: &apitypes.UploadMedia{Status: "pending", Path: "/.whisk/media/01UP"}},
			"01UP  hero.mp4  private  1 KB  waiting for its scan, conversion queued\n  plays at /.whisk/media/01UP\n"},
		{"a detail line", api.Upload{ID: "02", Filename: "a.pdf", Visibility: "private", Bytes: 2 << 20, Status: "unscanned", Detail: "too big to scan", FilePath: "/.whisk/file/02"},
			"02  a.pdf  private  2 MB  stored without a virus scan\n  too big to scan\n  opens at /.whisk/file/02\n"},
		{"an image", api.Upload{ID: "03", Filename: "a.jpg", Visibility: "public", Bytes: 5, Status: "clean", Image: &apitypes.UploadImage{Path: "/.whisk/img/03"}},
			"03  a.jpg  public  1 KB  scanned\n  shows at /.whisk/img/03?w=800\n"},
		{"an image that did not convert", api.Upload{ID: "03", Filename: "a.jpg", Visibility: "public", Bytes: 5, Status: "clean", Image: &apitypes.UploadImage{Path: "/.whisk/img/03", Detail: "not an image"}},
			"03  a.jpg  public  1 KB  scanned\n  not an image\n"},
		{"a path on the site", api.Upload{ID: "04", Filename: "a.pdf", Visibility: "public", Bytes: 5, Status: "clean", Path: "/docs/a.pdf", FileURL: "https://x/f"},
			"04  a.pdf  public  1 KB  scanned\n  opens at https://x/f\n  on the site at /docs/a.pdf\n"},
		{"a quarantined one shows no address", api.Upload{ID: "05", Filename: "bad.pdf", Visibility: "public", Bytes: 5, Status: "infected", Detail: "Eicar", Path: "/bad.pdf", FilePath: "/.whisk/file/05", Media: media},
			"05  bad.pdf  public  1 KB  quarantined\n  Eicar\n"},
	} {
		if got := uploadText(c.u); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if got := showText(api.Upload{ID: "06", Filename: "a", Visibility: "private", Status: "clean", URL: "https://signed"}); !strings.HasSuffix(got, "  download (15 minutes): https://signed\n") {
		t.Errorf("show text %q", got)
	}
	if got := setText(api.Upload{ID: "07", Filename: "a", Visibility: "public", Status: "clean", Canonical: "https://example.com/spec.pdf"}); !strings.HasSuffix(got, "  canonical https://example.com/spec.pdf\n") {
		t.Errorf("set text %q", got)
	}
	if got := setText(api.Upload{ID: "07", Filename: "a", Visibility: "public", Status: "clean"}); strings.Contains(got, "canonical") {
		t.Errorf("set text %q", got)
	}
}

func TestQuarantineOf(t *testing.T) {
	for _, c := range []struct {
		name    string
		u       api.Upload
		message string
	}{
		{"a clean upload", api.Upload{Status: "clean"}, ""},
		{"flagged without a reason", api.Upload{ID: "01", Key: "k/01", Filename: "a.pdf", Status: "infected"}, "a.pdf was quarantined: a virus scanner flagged it."},
		{"flagged with a reason", api.Upload{ID: "01", Key: "k/01", Filename: "a.pdf", Status: "infected", Detail: "Eicar-Test"}, "a.pdf was quarantined: Eicar-Test."},
	} {
		err := quarantineOf(c.u)
		if c.message == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		var oe *output.Error
		if !errors.As(err, &oe) || oe.Code != "OBJECT_QUARANTINED" || oe.Message != c.message || oe.Fix == "" || oe.Details["upload"] != "01" || oe.Details["key"] != "k/01" {
			t.Errorf("%s: %+v", c.name, err)
		}
	}
}

func TestFollowWanted(t *testing.T) {
	pending := api.Upload{Status: "authorised"}
	done := api.Upload{Status: "clean"}
	for _, c := range []struct {
		wait bool
		u    api.Upload
		want bool
	}{{true, pending, true}, {true, done, false}, {false, pending, false}, {false, done, false}} {
		if got := followWanted(c.wait, c.u); got != c.want {
			t.Errorf("followWanted(%v, %s) = %v", c.wait, c.u.Status, got)
		}
	}
}

func TestCheckUploadable(t *testing.T) {
	for _, c := range []struct {
		name   string
		isDir  bool
		size   int64
		err    error
		why    string
		fixHas string
	}{
		{"a file", false, 9, nil, "", ""},
		{"missing", false, 0, errors.New("open missing.mp4: no such file or directory"), "open missing.mp4: no such file or directory", "Pass the path of a file on this computer."},
		{"a folder", true, 4096, nil, "it is a folder", "--keep-paths"},
		{"empty", false, 0, nil, "it is empty", "something in it"},
		{"at the limit", false, maxUploadBytes, nil, "", ""},
		{"over 5 GB", false, maxUploadBytes + 1, nil, "it is 5.0 GB and one upload may be at most 5 GB", "Make the file smaller"},
		{"an error beats a folder", true, 0, errors.New("boom"), "boom", "Pass the path"},
	} {
		got := checkUploadable("/w/f", c.isDir, c.size, c.err)
		if c.why == "" {
			if got != nil {
				t.Errorf("%s: %+v", c.name, got)
			}
			continue
		}
		if got == nil || got.why != c.why || !strings.Contains(got.fix, c.fixHas) || got.path != "/w/f" {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		oe := uploadRefusal(got)
		if oe.Code != "INVALID_REQUEST" || oe.Message != "Cannot upload /w/f: "+c.why+"." || oe.Details["file"] != "/w/f" {
			t.Errorf("%s: refusal %+v", c.name, oe)
		}
	}
}

func TestPathFlagRefusals(t *testing.T) {
	open := uploadFile{file: &os.File{}}
	for _, c := range []struct {
		name   string
		nargs  int
		path   string
		files  []uploadFile
		args   []string
		args1  string
		target string
	}{
		{"no --path", 2, "", nil, nil, "", ""},
		{"one file", 1, "/x", []uploadFile{open}, []string{"a"}, "", ""},
		{"two files", 2, "/x", nil, nil, "--path names the path of one file.", ""},
		{"a folder", 1, "/x", []uploadFile{{}}, []string{"media"}, "", "--path names the path of one file, and media is a folder."},
		{"a folder with files", 1, "/x", []uploadFile{open, open}, []string{"media"}, "", "--path names the path of one file, and media is a folder."},
	} {
		got := pathArgsRefusal(c.nargs, c.path)
		if (got == nil) != (c.args1 == "") || (got != nil && (got.Code != "INVALID_REQUEST" || got.Message != c.args1)) {
			t.Errorf("%s: args %+v", c.name, got)
		}
		if c.args == nil {
			continue
		}
		got = pathTargetRefusal(c.args, c.path, c.files)
		if (got == nil) != (c.target == "") || (got != nil && (got.Code != "INVALID_REQUEST" || got.Message != c.target)) {
			t.Errorf("%s: target %+v", c.name, got)
		}
	}
}

func TestWithSitePath(t *testing.T) {
	files := []uploadFile{{name: "a"}}
	if got := withSitePath(files, "/videos/a.mp4"); got[0].sitePath != "/videos/a.mp4" || files[0].sitePath != "" {
		t.Errorf("%+v %+v", got, files)
	}
	if got := withSitePath(files, ""); got[0].sitePath != "" {
		t.Errorf("%+v", got)
	}
}

func TestTypeOfUpload(t *testing.T) {
	for _, c := range []struct{ given, detected, want string }{
		{"", "video/mp4", "video/mp4"},
		{"application/pdf", "video/mp4", "application/pdf"},
	} {
		if got := typeOfUpload(c.given, c.detected); got != c.want {
			t.Errorf("typeOfUpload(%q, %q) = %q", c.given, c.detected, got)
		}
	}
}

func TestResolvePath(t *testing.T) {
	for _, c := range []struct{ dir, path, want string }{
		{"/w", "hero.mp4", "/w/hero.mp4"},
		{"/w", "/abs/hero.mp4", "/abs/hero.mp4"},
		{"", "hero.mp4", "hero.mp4"},
		{"/w", "media/../hero.mp4", "/w/hero.mp4"},
	} {
		if got := resolvePath(c.dir, c.path); got != c.want {
			t.Errorf("resolvePath(%q, %q) = %q, want %q", c.dir, c.path, got, c.want)
		}
	}
}

func TestWalkAction(t *testing.T) {
	for _, c := range []struct {
		name           string
		isDir, regular bool
		want           walkStep
	}{
		{"hero.mp4", false, true, walkStep{Keep: true}},
		{"posters", true, false, walkStep{Descend: true}},
		{".DS_Store", false, true, walkStep{}},
		{".git", true, false, walkStep{}},
		{"link", false, false, walkStep{}},
	} {
		if got := walkAction(c.name, c.isDir, c.regular); got != c.want {
			t.Errorf("walkAction(%q) = %+v, want %+v", c.name, got, c.want)
		}
	}
	rels, err := joinWalks([]walkResult{{rels: []string{"a"}}, {rels: []string{"b/c", "b/d"}}, {}})
	if err != nil || strings.Join(rels, ",") != "a,b/c,b/d" {
		t.Errorf("joinWalks = %v %v", rels, err)
	}
	if _, err := joinWalks([]walkResult{{rels: []string{"a"}}, {err: errors.New("denied")}}); err == nil {
		t.Error("an unreadable folder was passed over")
	}
}

func TestUploadTargetsOf(t *testing.T) {
	for _, c := range []struct {
		name   string
		keep   bool
		facts  []argFacts
		want   []uploadTarget
		folder bool
		why    string
	}{
		{"files without --keep-paths", false, []argFacts{{path: "/w/a.mp4"}, {path: "/w/b.mp4"}}, []uploadTarget{{"/w/a.mp4", ""}, {"/w/b.mp4", ""}}, false, ""},
		{"a folder without --keep-paths is passed on to be refused", false, []argFacts{{path: "/w/media", isDir: true}}, []uploadTarget{{"/w/media", ""}}, false, ""},
		{"a loose file with --keep-paths", true, []argFacts{{path: "/w/loose.pdf"}}, []uploadTarget{{"/w/loose.pdf", "/loose.pdf"}}, false, ""},
		{"a missing file with --keep-paths", true, []argFacts{{path: "/w/missing.pdf"}}, []uploadTarget{{"/w/missing.pdf", "/missing.pdf"}}, false, ""},
		{"a folder keeps each place under it", true, []argFacts{
			{path: "/w/public", isDir: true, rels: []string{"posters/vlock install.jpg", "specs/bracket.step"}},
			{path: "/w/loose.pdf"},
		}, []uploadTarget{{"/w/public/posters/vlock install.jpg", "/posters/vlock install.jpg"}, {"/w/public/specs/bracket.step", "/specs/bracket.step"}, {"/w/loose.pdf", "/loose.pdf"}}, true, ""},
		{"an empty folder", true, []argFacts{{path: "/w/empty", isDir: true}}, nil, false, "it holds no files"},
		{"an unreadable folder", true, []argFacts{{path: "/w/locked", isDir: true, walkErr: errors.New("permission denied")}}, nil, false, "permission denied"},
	} {
		got, folder, terr := uploadTargetsOf(c.keep, c.facts)
		if c.why != "" {
			if terr == nil || terr.why != c.why || got != nil {
				t.Errorf("%s: %+v %+v", c.name, got, terr)
			}
			continue
		}
		if terr != nil || folder != c.folder || len(got) != len(c.want) {
			t.Errorf("%s: %+v %v %+v", c.name, got, folder, terr)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: target %d = %+v, want %+v", c.name, i, got[i], c.want[i])
			}
		}
	}
}

func TestUploadFileOf(t *testing.T) {
	held := &os.File{}
	if got := uploadFileOf(held, "/w/a.pdf", 3, "application/pdf", "/a.pdf", false); got.file != held || got.name != "a.pdf" || got.size != 3 || got.sitePath != "/a.pdf" {
		t.Errorf("%+v", got)
	}
	if got := uploadFileOf(held, "/w/a.pdf", 3, "application/pdf", "/a.pdf", true); got.file != nil {
		t.Errorf("a file in a folder is held open: %+v", got)
	}
}

func TestResendPlan(t *testing.T) {
	unit := 2 * time.Second
	for _, c := range []struct {
		name    string
		code    string
		attempt int
		size    int64
		again   bool
		delay   time.Duration
	}{
		{"the store did not take it", "PLATFORM_UNAVAILABLE", 1, 3, true, unit},
		{"second resend waits longer", "PLATFORM_UNAVAILABLE", 2, 3, true, 2 * unit},
		{"gives up after two resends", "PLATFORM_UNAVAILABLE", 3, 3, false, 3 * unit},
		{"a large file carries on in parts instead", "PLATFORM_UNAVAILABLE", 1, 100, false, unit},
		{"at the parts size", "PLATFORM_UNAVAILABLE", 1, 16, true, unit},
		{"another failure is final", "INVALID_REQUEST", 1, 3, false, unit},
		{"no failure", "", 1, 3, false, unit},
	} {
		again, delay := resendPlan(c.code, c.attempt, c.size, 16, unit)
		if again != c.again || delay != c.delay {
			t.Errorf("%s: %v %v", c.name, again, delay)
		}
	}
	if errCodeOf(output.New("PLATFORM_UNAVAILABLE", "m", "f", nil)) != "PLATFORM_UNAVAILABLE" || errCodeOf(errors.New("x")) != "" || errCodeOf(nil) != "" {
		t.Error("errCodeOf")
	}
}

func TestLocalCopies(t *testing.T) {
	for _, c := range []struct {
		transcode bool
		ct        string
		want      bool
	}{{true, "video/mp4", true}, {true, "Audio/mpeg", true}, {true, "image/png", false}, {false, "video/mp4", false}} {
		if got := localCopies(c.transcode, c.ct); got != c.want {
			t.Errorf("localCopies(%v, %q) = %v", c.transcode, c.ct, got)
		}
	}
}

func TestUploadType(t *testing.T) {
	mp4 := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
	for _, c := range []struct {
		name string
		head []byte
		want string
	}{
		{"hero.mp4", nil, "video/mp4"},
		{"HERO.MOV", nil, "video/quicktime"},
		{"song.mp3", nil, "audio/mpeg"},
		{"photo.HEIC", nil, "image/heic"},
		{"logo.png", nil, "image/png"},
		{"Veetu-Seismic-Brace-Kit-3mm.step", []byte("ISO-10303-21;"), "model/step"},
		{"trapeze.glb", nil, "model/gltf-binary"},
		{"price-list.xlsx", nil, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"no-extension", mp4, "video/mp4"},
		{"no-extension", []byte("%PDF-1.7"), "application/pdf"},
		{"no-extension", []byte("plain words"), "text/plain; charset=utf-8"},
	} {
		if got := uploadType(c.name, c.head); got != c.want {
			t.Errorf("uploadType(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestUploadSettled(t *testing.T) {
	media := func(s apitypes.MediaStatus) *apitypes.UploadMedia { return &apitypes.UploadMedia{Status: s} }
	for _, c := range []struct {
		u    api.Upload
		want bool
	}{
		{api.Upload{Status: "authorised"}, false},
		{api.Upload{Status: "missing"}, false},
		{api.Upload{Status: "infected"}, true},
		{api.Upload{Status: "clean"}, true},
		{api.Upload{Status: "unscanned", Media: media("pending")}, false},
		{api.Upload{Status: "clean", Media: media("converting")}, false},
		{api.Upload{Status: "clean", Media: media("ready")}, true},
		{api.Upload{Status: "clean", Media: media("failed")}, true},
		{api.Upload{Status: "unscanned", Media: media("held")}, true},
	} {
		if got := uploadSettled(c.u); got != c.want {
			t.Errorf("uploadSettled(%s, %+v) = %v", c.u.Status, c.u.Media, got)
		}
	}
}

func TestAlreadyThere(t *testing.T) {
	held := []api.Upload{
		{ID: "02", Path: "/a.pdf", Bytes: 10, Status: apitypes.UploadClean, Visibility: "public"},
		{ID: "01", Path: "/a.pdf", Bytes: 99, Status: apitypes.UploadClean, Visibility: "public"},
		{ID: "03", Path: "/big.pdf", Bytes: 10, Status: apitypes.UploadUnscanned, Visibility: "public"},
		{ID: "04", Path: "/half.pdf", Bytes: 10, Status: apitypes.UploadAuthorised, Visibility: "public"},
		{ID: "05", Path: "/bad.pdf", Bytes: 10, Status: apitypes.UploadInfected, Visibility: "public"},
	}
	for _, c := range []struct {
		name       string
		f          uploadFile
		visibility string
		want       string
	}{
		{"the newest upload at the path, the same size", uploadFile{sitePath: "/a.pdf", size: 10}, "public", "02"},
		{"another size goes up", uploadFile{sitePath: "/a.pdf", size: 99}, "public", ""},
		{"another visibility goes up", uploadFile{sitePath: "/a.pdf", size: 10}, "private", ""},
		{"stored without a scan counts", uploadFile{sitePath: "/big.pdf", size: 10}, "public", "03"},
		{"one that never finished goes up", uploadFile{sitePath: "/half.pdf", size: 10}, "public", ""},
		{"a quarantined one goes up", uploadFile{sitePath: "/bad.pdf", size: 10}, "public", ""},
		{"a new path goes up", uploadFile{sitePath: "/new.pdf", size: 10}, "public", ""},
		{"a file with no path always goes up", uploadFile{size: 10}, "public", ""},
	} {
		u, ok := alreadyThere(c.f, c.visibility, held)
		if got := map[bool]string{true: u.ID}[ok]; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestFolderFilesReadsVisibleFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"public/posters/a b.jpg", "public/specs/c.step", "public/.DS_Store", "public/.git/HEAD", "public/z.pdf"} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700))
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600))
	}
	got, err := folderFiles(filepath.Join(dir, "public"))
	must(t, err)
	if want := "posters/a b.jpg,specs/c.step,z.pdf"; strings.Join(got, ",") != want {
		t.Errorf("folderFiles = %v, want %s", got, want)
	}
	if _, err := folderFiles(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing folder was read")
	}
}

func TestUploadLog(t *testing.T) {
	stderr := &bytes.Buffer{}
	for _, c := range []struct {
		quiet, json bool
		want        io.Writer
	}{{false, false, stderr}, {true, false, io.Discard}, {false, true, io.Discard}} {
		if got := (&session{quiet: c.quiet, json: c.json, env: Env{Stderr: stderr}}).uploadLog(); got != c.want {
			t.Errorf("quiet %v, json %v: %v", c.quiet, c.json, got)
		}
	}
}
