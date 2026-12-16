package whisk

import (
	"errors"
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/output"
)

func TestParseAppRefs(t *testing.T) {
	asked := 0
	org := func() (string, error) { asked++; return "acme", nil }
	cases := []struct {
		name string
		args []string
		want []appRef
		code string
	}{
		{"bare names take the current org", []string{"crm", "shop"}, []appRef{{"acme", "crm"}, {"acme", "shop"}}, ""},
		{"an org names its own", []string{"examples/visitors", "crm"}, []appRef{{"examples", "visitors"}, {"acme", "crm"}}, ""},
		{"an ID passes as it is", []string{"01J9Z8Q4K3M5N7P2R6T8V0W1X3"}, []appRef{{"acme", "01J9Z8Q4K3M5N7P2R6T8V0W1X3"}}, ""},
		{"no app after the org", []string{"acme/"}, nil, "INVALID_REQUEST"},
		{"no org before the app", []string{"/crm"}, nil, "INVALID_REQUEST"},
		{"too many parts", []string{"a/b/c"}, nil, "INVALID_REQUEST"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseAppRefs(c.args, org)
			if c.code != "" {
				if outputCode(err) != c.code {
					t.Fatalf("want %s, got %v", c.code, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
	asked = 0
	if _, err := parseAppRefs([]string{"examples/visitors"}, org); err != nil || asked != 0 {
		t.Fatalf("an org was looked up when every name had its own: asked %d, %v", asked, err)
	}
	if _, err := parseAppRefs([]string{"crm"}, func() (string, error) { return "", errors.New("no org") }); err == nil {
		t.Fatal("a bare name with no org to act on was accepted")
	}
}

func outputCode(err error) string {
	var e *output.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestUniqueTargetsAndDeleteURL(t *testing.T) {
	ts := uniqueTargets([]deleteTarget{
		{org: "acme", id: "A1", slug: "crm"},
		{org: "acme", id: "A1", slug: "crm"},
		{org: "examples", id: "B2", slug: "visitors"},
	})
	if len(ts) != 2 {
		t.Fatalf("duplicates kept: %+v", ts)
	}
	if got := deleteURL("https://whisk.run", ts); got != "https://whisk.run/delete-apps?apps=acme:A1,examples:B2" {
		t.Fatalf("url: %s", got)
	}
}
