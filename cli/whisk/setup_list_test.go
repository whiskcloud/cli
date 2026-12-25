package whisk

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/whisk-run/contract/manifest"
)

func TestSetupLeft(t *testing.T) {
	no := false
	body := `{"ready": false, "items": [
		{"key": "domain", "label": "Own domain", "required": false, "done": false, "fix": "Add it."},
		{"key": "orders", "label": "Who hears of orders", "required": true, "done": false, "fix": "Enter it.", "steps": ["Ask.", "Send it."]},
		{"key": "policies", "label": "Policies", "required": false, "done": null, "fix": "Write them."},
		{"key": "name", "label": "Name", "required": true, "done": true, "fix": "x"},
		{"key": "pay", "label": "Payment", "required": true, "done": false, "fix": "Connect Stripe."}],
		"values": {"orders_email": ""}}`
	ready, left, ok := setupLeft([]byte(body))
	keys := make([]string, 0, len(left))
	for _, it := range left {
		keys = append(keys, it.Key)
	}
	if !ok || ready || !reflect.DeepEqual(keys, []string{"orders", "pay", "domain", "policies"}) {
		t.Fatalf("setupLeft = %v %v %v", ready, keys, ok)
	}
	if left[0].Done == nil || *left[0].Done != no || len(left[0].Steps) != 2 || left[3].Done != nil {
		t.Fatalf("items = %+v", left)
	}

	for _, bad := range []string{``, `[]`, `{"items": []}`, `{"ready": "no"}`, `<html>`} {
		if _, _, ok := setupLeft([]byte(bad)); ok {
			t.Errorf("setupLeft(%q) took it for a setup list", bad)
		}
	}
	if ready, left, ok := setupLeft([]byte(`{"ready": true, "items": []}`)); !ok || !ready || len(left) != 0 {
		t.Errorf("all done = %v %v %v", ready, left, ok)
	}
}

func TestSetupLines(t *testing.T) {
	no := false
	left := []setupItem{
		{Key: "orders", Label: "Who hears of orders", Required: true, Done: &no, Fix: "Enter it.", Steps: []string{"Ask."}},
		{Key: "domain", Label: "Own domain", Done: &no, Fix: "Add it."},
		{Key: "policies", Label: "Policies", Fix: "Write them."},
	}
	got := strings.Join(setupLines("/admin/whisk/setup", false, left), "\n")
	want := `Setup: the app needs these from the business before it works for its customers.
  [required] Who hears of orders: Enter it.
      - Ask.
  [recommended] Own domain: Add it.
  [check] Policies: Write them.
Walk the person through each, required ones first; whisk call GET /admin/whisk/setup shows the list again.`
	if got != want {
		t.Fatalf("setupLines =\n%s\nwant\n%s", got, want)
	}
	if lines := setupLines("/s", true, left[1:]); !strings.HasPrefix(lines[0], "Setup: recommended") {
		t.Errorf("ready heading = %q", lines[0])
	}
	if lines := setupLines("/s", true, []setupItem{}); lines != nil {
		t.Errorf("nothing left prints %q", lines)
	}
}

func TestSetupPathOf(t *testing.T) {
	shop, _ := manifest.Parse([]byte("whisk: 1\nname: shop\nadmin:\n  path: /app\n  setup: /admin/whisk/setup\n"))
	noList, _ := manifest.Parse([]byte("whisk: 1\nname: site\nadmin:\n  path: /app\n"))
	noAdmin, _ := manifest.Parse([]byte("whisk: 1\nname: site\n"))
	for _, c := range []struct {
		name   string
		m      manifest.Manifest
		err    error
		appURL string
		want   string
	}{
		{"a setup list", shop, nil, "https://shop.example", "/admin/whisk/setup"},
		{"no admin", noAdmin, nil, "https://shop.example", ""},
		{"no setup list", noList, nil, "https://shop.example", ""},
		{"no manifest", shop, errors.New("missing"), "https://shop.example", ""},
		{"no address for the app", shop, nil, "", ""},
	} {
		if got := setupPathOf(c.m, c.err, c.appURL); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestSetupAnswerUsable(t *testing.T) {
	for _, c := range []struct {
		name string
		a    callAnswer
		err  error
		want bool
	}{
		{"an answer", callAnswer{Status: 200}, nil, true},
		{"not found", callAnswer{Status: 404}, nil, false},
		{"cut short", callAnswer{Status: 200, Truncated: true}, nil, false},
		{"no answer", callAnswer{}, errors.New("timeout"), false},
	} {
		if got := setupAnswerUsable(c.a, c.err); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestSetupView(t *testing.T) {
	got, lines := setupView("/admin/whisk/setup", []byte(`{"ready": false, "items": [{"key": "orders", "label": "Who hears of orders", "required": true, "done": false, "fix": "Enter it."}]}`))
	if got == nil || got["ready"] != false || got["path"] != "/admin/whisk/setup" || len(got["left"].([]setupItem)) != 1 || len(lines) != 3 {
		t.Fatalf("setupView = %v %q", got, lines)
	}
	if got, lines := setupView("/s", []byte(`<html>not a list</html>`)); got != nil || lines != nil {
		t.Errorf("an answer that is no list: %v %q", got, lines)
	}
	if got, lines := setupView("/s", []byte(`{"ready": true, "items": []}`)); got == nil || got["ready"] != true || len(lines) != 0 {
		t.Errorf("all done: %v %q", got, lines)
	}
}

func TestSetupAnswered(t *testing.T) {
	body := []byte(`{"ready": true, "items": []}`)
	if got, _ := setupAnswered("/s", callAnswer{Status: 200, Body: body}, nil); got["ready"] != true {
		t.Errorf("an answer that can be used: %v", got)
	}
	if got, lines := setupAnswered("/s", callAnswer{Status: 500, Body: body}, nil); got != nil || lines != nil {
		t.Errorf("an answer that failed: %v %v", got, lines)
	}
}
