package whisk

import (
	"strings"
	"testing"

	"github.com/whisk-run/contract/apitypes"
)

func TestLinkTexts(t *testing.T) {
	approved := apitypes.AppLink{ID: "l1", Caller: "website", Target: "orders", State: apitypes.AppLinkApproved}
	proposed := apitypes.AppLink{ID: "l2", Caller: "data", Target: "crm", State: apitypes.AppLinkProposed}
	cases := []struct {
		name, got string
		says      []string
	}{
		{"no links", linksText(nil), []string{"whisk link <caller> <target>"}},
		{"a list", linksText([]apitypes.AppLink{approved, proposed}), []string{"l1  website may call orders  approved", "l2  data may call crm  waiting"}},
		{"linked at once", linkedText(approved), []string{"website may call orders now", "whisk unlink l1"}},
		{"proposed", linkedText(proposed), []string{"Proposed data calling crm", "whisk links approve l2"}},
	}
	for _, c := range cases {
		for _, want := range c.says {
			if !strings.Contains(c.got, want) {
				t.Errorf("%s: %q lacks %q", c.name, c.got, want)
			}
		}
	}
}

func TestLinkReason(t *testing.T) {
	if linkReason([]string{"a", "b"}) != "" || linkReason([]string{"a", "b", "the site shows stock"}) != "the site shows stock" {
		t.Error("the third argument is the reason, and none means none")
	}
}
