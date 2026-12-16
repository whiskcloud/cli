package whisk

import (
	"errors"
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func TestEventData(t *testing.T) {
	files := map[string][]byte{
		"plain.json":   []byte(`{"id":42}`),
		"bom.json":     append([]byte{0xEF, 0xBB, 0xBF}, `{"id":42}`...),
		"utf16.json":   {0xFF, 0xFE, '{', 0, '"', 0, 'i', 0, 'd', 0, '"', 0, ':', 0, '4', 0, '2', 0, '}', 0, '\r', 0, '\n', 0},
		"utf16be.json": {0xFE, 0xFF, 0, '{', 0, '"', 0, 'i', 0, 'd', 0, '"', 0, ':', 0, '4', 0, '2', 0, '}'},
		"array.json":   []byte(`[1,2]`),
	}
	read := func(path string) ([]byte, error) {
		if b, ok := files[path]; ok {
			return b, nil
		}
		return nil, errors.New("no such file")
	}
	want := map[string]any{"id": float64(42)}
	cases := []struct {
		name, data, file string
		want             map[string]any
		code             string
	}{
		{name: "nothing", want: map[string]any{}},
		{name: "inline", data: `{"id":42}`, want: want},
		{name: "inline not JSON", data: `{id:42}`, code: "INVALID_REQUEST"},
		{name: "file", file: "plain.json", want: want},
		{name: "at file", data: "@plain.json", want: want},
		{name: "utf-8 bom", file: "bom.json", want: want},
		{name: "utf-16le from powershell", file: "utf16.json", want: want},
		{name: "utf-16be", data: "@utf16be.json", want: want},
		{name: "not an object", file: "array.json", code: "INVALID_REQUEST"},
		{name: "missing file", file: "gone.json", code: "INVALID_REQUEST"},
		{name: "both", data: `{"id":1}`, file: "plain.json", code: "INVALID_REQUEST"},
		{name: "at file and file", data: "@plain.json", file: "plain.json", code: "INVALID_REQUEST"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := eventData(c.data, c.file, read)
			if c.code != "" {
				var oe *output.Error
				if !errors.As(err, &oe) || oe.Code != c.code || oe.Fix == "" {
					t.Fatalf("want %s, got %v", c.code, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, %v; want %v", got, err, c.want)
			}
		})
	}
}

func TestNewestRuns(t *testing.T) {
	runs := []api.Run{{ID: "c"}, {ID: "b"}, {ID: "a"}}
	for _, c := range []struct {
		n    uint
		want int
	}{{0, 3}, {1, 1}, {2, 2}, {3, 3}, {9, 3}} {
		got := newestRuns(runs, c.n)
		if len(got) != c.want || got[0].ID != "c" {
			t.Errorf("newestRuns(%d) = %v, want the newest %d", c.n, got, c.want)
		}
	}
	if got := newestRuns(nil, 5); len(got) != 0 {
		t.Errorf("no runs gave %v", got)
	}
}
