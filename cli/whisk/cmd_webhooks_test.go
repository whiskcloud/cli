package whisk

import (
	"errors"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/manifest"
)

func TestAddWebhookEntry(t *testing.T) {
	base := "whisk: 1\nname: my-app\n\nroutes:\n  public: [\"/\"]\n"
	cases := []struct {
		name        string
		manifest    string
		wantSecrets []string
		added       bool
	}{
		{
			name:        "no webhooks block",
			manifest:    base + "\nsecrets: [OTHER]\n",
			wantSecrets: []string{"OTHER", "STRIPE_WEBHOOK_SECRET"},
			added:       true,
		},
		{
			name:        "an existing block gains an entry",
			manifest:    base + "\nsecrets: [STRIPE_WEBHOOK_SECRET]\n\nwebhooks:\n  - name: github\n    preset: github\n    secret: STRIPE_WEBHOOK_SECRET\n    handler: /hooks/github\n",
			wantSecrets: []string{"STRIPE_WEBHOOK_SECRET"},
		},
		{
			name:        "secrets as a list",
			manifest:    base + "\nsecrets:\n  - OTHER\n",
			wantSecrets: []string{"STRIPE_WEBHOOK_SECRET", "OTHER"},
			added:       true,
		},
		{
			name:        "no secrets at all",
			manifest:    base,
			wantSecrets: []string{"STRIPE_WEBHOOK_SECRET"},
			added:       true,
		},
		{
			name:        "a trailing block that is not webhooks",
			manifest:    base + "\nsecrets: [STRIPE_WEBHOOK_SECRET]\n\nwebhooks:\n  - name: github\n    preset: github\n    secret: STRIPE_WEBHOOK_SECRET\n    handler: /hooks/github\n\nstorage: true\n",
			wantSecrets: []string{"STRIPE_WEBHOOK_SECRET"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text, added, err := addWebhookEntryText(manifest.Parse, c.manifest, "stripe", "stripe", "STRIPE_WEBHOOK_SECRET", "/hooks/stripe")
			if err != nil {
				t.Fatalf("addWebhookEntryText: %v", err)
			}
			if added != c.added {
				t.Errorf("added secret = %v, want %v", added, c.added)
			}
			raw := text
			m, err := manifest.Parse([]byte(raw))
			if err != nil {
				t.Fatalf("the result does not parse: %v\n%s", err, raw)
			}
			src, ok := m.WebhookByName("stripe")
			if !ok {
				t.Fatalf("stripe was not added:\n%s", raw)
			}
			if src.Preset != "stripe" || src.Handler != "/hooks/stripe" || src.Secret != "STRIPE_WEBHOOK_SECRET" {
				t.Errorf("source = %+v", src)
			}
			for _, want := range c.wantSecrets {
				if !namesInclude(m.Secrets, want) {
					t.Errorf("secrets %v missing %s", m.Secrets, want)
				}
			}
			if strings.Contains(c.manifest, "github") {
				if _, ok := m.WebhookByName("github"); !ok {
					t.Errorf("the existing source was lost:\n%s", raw)
				}
			}
			if strings.Contains(c.manifest, "storage: true") && !m.Storage {
				t.Errorf("the block after webhooks was lost:\n%s", raw)
			}
		})
	}
}

func TestAddWebhookEntryTextRefusals(t *testing.T) {
	good := "whisk: 1\nname: my-app\n\nroutes:\n  public: [\"/\"]\n"
	for _, c := range []struct {
		name, manifest, handler, message string
	}{
		{"an unparsable manifest", "whisk: 1\nname: [unterminated\n", "/hooks/stripe", "whisk.yaml does not parse, so it cannot be edited."},
		{"an edit that would leave it invalid", good, "not a route", "The edit would leave whisk.yaml invalid, so nothing was written."},
	} {
		text, added, err := addWebhookEntryText(manifest.Parse, c.manifest, "stripe", "stripe", "S", c.handler)
		var oe *output.Error
		if !errors.As(err, &oe) || oe.Code != "MANIFEST_INVALID" || oe.Message != c.message || text != "" || added {
			t.Errorf("%s: %q %v %v", c.name, text, added, err)
		}
	}
	if got := manifestMissing("/w/whisk.yaml"); got.Code != "MANIFEST_INVALID" || got.Message != "whisk.yaml was not found at /w/whisk.yaml." {
		t.Errorf("%+v", got)
	}
}

func TestOnlySource(t *testing.T) {
	for _, c := range []struct {
		sources []api.Source
		want    string
		says    string
	}{
		{nil, "", "no webhook sources"},
		{[]api.Source{{Name: "stripe"}}, "stripe", ""},
		{[]api.Source{{Name: "stripe"}, {Name: "github"}}, "", "stripe, github"},
	} {
		got, err := onlySource(c.sources)
		if got != c.want || (err == nil) != (c.says == "") || (err != nil && !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%v: got %q, %v", c.sources, got, err)
		}
	}
}
