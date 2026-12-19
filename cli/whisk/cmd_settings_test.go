package whisk

import (
	"reflect"
	"testing"

	"github.com/whisk-run/contract/apitypes"
)

func TestSettingsChange(t *testing.T) {
	for _, tc := range []struct {
		name, verb string
		args       []string
		want       apitypes.WhiskYAMLChange
	}{
		{"a list item", "add", []string{"accepted_callers", "website", "shop"}, apitypes.WhiskYAMLChange{Add: map[string][]string{"accepted_callers": {"website", "shop"}}}},
		{"a removal", "remove", []string{"calls", "orders"}, apitypes.WhiskYAMLChange{Remove: map[string][]string{"calls": {"orders"}}}},
		{"a YAML list", "set", []string{"calls", "[orders, stock]"}, apitypes.WhiskYAMLChange{Set: map[string]any{"calls": []any{"orders", "stock"}}}},
		{"a word stays a word", "set", []string{"egress", "closed"}, apitypes.WhiskYAMLChange{Set: map[string]any{"egress": "closed"}}},
		{"null removes", "set", []string{"always_on", "null"}, apitypes.WhiskYAMLChange{Set: map[string]any{"always_on": nil}}},
	} {
		value, err := settingValue(tc.args[0], settingValueText(tc.verb, tc.args))
		got := settingsChange(tc.verb, tc.args, value)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %#v %v", tc.name, got, err)
		}
	}
	if _, err := settingValue("calls", "[orders"); err == nil {
		t.Error("a value that is not YAML was taken")
	}
}

func TestSettingsLine(t *testing.T) {
	for _, tc := range []struct {
		out  apitypes.WhiskYAMLChanged
		want string
	}{
		{apitypes.WhiskYAMLChanged{Changed: []string{}}, "acme/crm's whisk.yaml already says that. Nothing changed."},
		{apitypes.WhiskYAMLChanged{Commit: "0123456789abcdef", Changed: []string{"accepted_callers"}, DeployID: "d1"},
			"Changed accepted_callers in acme/crm's whisk.yaml (commit 0123456). Applying it without a build as deploy d1: whisk deploys info d1"},
		{apitypes.WhiskYAMLChanged{Commit: "0123456789abcdef", Changed: []string{"routes"}, DeployID: "d1", InPlace: true},
			"Changed routes in acme/crm's whisk.yaml (commit 0123456). Applied at once, with nothing restarted."},
	} {
		if got := settingsLine("acme", "crm", tc.out); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
