package whisk

import (
	"reflect"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestRenderLogDestinations(t *testing.T) {
	const page = "https://whisk.run/o/acme/settings#logs"
	const plan = "The business's plan does not include forwarding logs. An owner changes the plan at https://whisk.run/o/acme/billing.\n"
	header := []string{"ID", "KIND", "WHERE", "STATUS", "LINES SENT", "LAST SENT", "LAST ERROR"}
	failing := apitypes.LogDestination{ID: "ld1", Kind: "datadog", Where: "Datadog (datadoghq.eu)", Status: "failing", LinesSent: 1200,
		LastSentAt: time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC), LastError: "answered 403 forbidden"}
	failingRow := []string{"ld1", "datadog", "Datadog (datadoghq.eu)", "failing", "1200", "2026-10-03 09:00:00", "answered 403 forbidden"}
	fresh := apitypes.LogDestination{ID: "ld2", Kind: "https", Where: "https://logs.example.com", Status: "waiting"}
	freshRow := []string{"ld2", "https", "https://logs.example.com", "waiting", "0", "-", "-"}
	cases := []struct {
		name string
		list api.LogDestinations
		want tabledText
	}{
		{"on the plan, one failing", api.LogDestinations{Included: true, Items: []apitypes.LogDestination{failing}}, tabledText{Header: header, Rows: [][]string{failingRow}}},
		{"on the plan, never sent", api.LogDestinations{Included: true, Items: []apitypes.LogDestination{failing, fresh}}, tabledText{Header: header, Rows: [][]string{failingRow, freshRow}}},
		{"not on the plan, none", api.LogDestinations{}, tabledText{Before: plan}},
		{"on the plan, none", api.LogDestinations{Included: true}, tabledText{Before: "Logs are not forwarded anywhere. An owner adds a destination at " + page + ".\n"}},
		{"off the plan, still has some", api.LogDestinations{Items: []apitypes.LogDestination{fresh}}, tabledText{Before: plan, Header: header, Rows: [][]string{freshRow}}},
	}
	for _, c := range cases {
		if got := renderLogDestinations(time.UTC, c.list, page); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
