package stub

import (
	"strconv"
	"strings"
	"testing"

	"github.com/whisk-run/contract/cdnpurge"
)

func TestCDNPurgeProblem(t *testing.T) {
	tooMany := make([]string, cdnpurge.MaxPaths+1)
	for i := range tooMany {
		tooMany[i] = "/p/" + strconv.Itoa(i)
	}
	for _, tc := range []struct {
		name  string
		paths []string
		why   string
	}{
		{"everything", nil, ""},
		{"a path and a prefix", []string{"/entries/42", "/entries/*"}, ""},
		{"no leading slash", []string{"entries"}, `The path "entries"`},
		{"a star in the middle", []string{"/a*/b"}, `The path "/a*/b"`},
		{"too many", tooMany, "A purge names at most"},
	} {
		got := cdnPurgeProblem(tc.paths)
		if (got == nil) != (tc.why == "") {
			t.Errorf("%s: problem = %v, want one containing %q", tc.name, got, tc.why)
			continue
		}
		if got != nil && (got.Error.Code != "INVALID_REQUEST" || !strings.Contains(got.Error.Message, tc.why) || got.Error.Fix == "") {
			t.Errorf("%s: problem = %+v, want INVALID_REQUEST naming %q with a fix", tc.name, got.Error, tc.why)
		}
	}
}

func TestBearerMatches(t *testing.T) {
	for _, tc := range []struct {
		name, header, token string
		want                bool
	}{
		{"the token", "Bearer whsk_service_x", "whsk_service_x", true},
		{"no header", "", "whsk_service_x", false},
		{"no header, empty token", "", "", false},
		{"another token", "Bearer nope", "whsk_service_x", false},
		{"no scheme", "whsk_service_x", "whsk_service_x", true},
		{"a prefix of the token", "Bearer whsk_service", "whsk_service_x", false},
	} {
		if got := bearerMatches(tc.header, tc.token); got != tc.want {
			t.Errorf("%s: bearerMatches = %v, want %v", tc.name, got, tc.want)
		}
	}
}
