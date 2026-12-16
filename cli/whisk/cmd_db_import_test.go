package whisk

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/output"
)

type fakeInfo struct {
	dir  bool
	size int64
}

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return f.size }
func (f fakeInfo) Mode() os.FileMode  { return 0 }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.dir }
func (f fakeInfo) Sys() any           { return nil }

func TestDumpProblem(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		name             string
		info             os.FileInfo
		statErr, readErr error
		head             []byte
		seekErr          error
		want             string
	}{
		{"custom dump", fakeInfo{size: 9}, nil, nil, []byte("PGDMP"), nil, ""},
		{"plain sql", fakeInfo{}, nil, nil, []byte("--\n-- "), nil, "it is not a pg_dump custom-format archive"},
		{"directory", fakeInfo{dir: true}, nil, boom, []byte{0, 0, 0, 0, 0}, nil, "it is a directory"},
		{"stat failed", nil, boom, nil, []byte("PGDMP"), nil, "boom"},
		{"short read", fakeInfo{}, nil, boom, []byte("PG\x00\x00\x00"), nil, "boom"},
		{"seek failed", fakeInfo{}, nil, nil, []byte("PGDMP"), boom, "boom"},
	} {
		got := dumpProblem(c.info, c.statErr, c.readErr, c.head, c.seekErr)
		text := ""
		if got != nil {
			text = got.Error()
		}
		if text != c.want {
			t.Errorf("%s: got %q want %q", c.name, text, c.want)
		}
	}
}

func TestDumpErrors(t *testing.T) {
	e := dumpError("a.sql", errors.New("it is not a pg_dump custom-format archive"))
	if !strings.Contains(e.Error(), "Cannot import a.sql: it is not") {
		t.Errorf("message: %v", e)
	}
	var oe *output.Error
	if !errors.As(e, &oe) || oe.Code != "INVALID_REQUEST" || !strings.Contains(oe.Fix, "pg_dump -Fc") {
		t.Errorf("error: %+v", e)
	}
	o := dumpOpenError("m.dump", errors.New("no such file"))
	if !strings.Contains(o.Error(), "Cannot read m.dump: no such file.") {
		t.Errorf("open: %v", o)
	}
	if dumpSize(nil) != 0 || dumpSize(fakeInfo{size: 7}) != 7 {
		t.Error("size")
	}
}
