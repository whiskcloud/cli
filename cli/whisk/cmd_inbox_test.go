package whisk

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"

	"github.com/whisk-run/contract/inbound"
)

func TestComposeMessage(t *testing.T) {
	now := time.Date(2026, 10, 9, 8, 0, 0, 0, time.UTC)
	file := []byte(strings.Repeat("%PDF-1.4 lab result\n", 20))
	cases := []struct {
		name     string
		filename string
		file     []byte
		want     int
	}{
		{"text only", "", nil, 0},
		{"one attachment", "dir/../b7 result.pdf", file, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw := composeMessage("Lab <results@lab.example>", "lab.dev@in.localhost", "Batch\n7", "See attached.", c.filename, c.file, now)
			m, err := inbound.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(m.From, "results@lab.example") || m.Subject != "Batch 7" || strings.TrimSpace(m.Text) != "See attached." || len(m.Attachments) != c.want {
				t.Fatalf("parsed: %+v", m)
			}
			if c.want == 1 && (string(m.Attachments[0].Content) != string(file) || m.Attachments[0].Filename != "b7-result.pdf") {
				t.Fatalf("attachment: %q %d bytes", m.Attachments[0].Filename, len(m.Attachments[0].Content))
			}
		})
	}
}

func TestStubReply(t *testing.T) {
	const url = "http://127.0.0.1:3001/v1/stub/inbox"
	const check = "Check that whisk dev is running for this app, and pass --port with the port it was started on."
	cases := []struct {
		name   string
		status int
		body   string
		want   map[string]any
		err    *output.Error
	}{
		{"delivered", 202, `{"id":"01M","delivered":true}`, map[string]any{"id": "01M", "delivered": true}, nil},
		{"error body keeps its code", 404, `{"error":{"code":"INBOX_NOT_DECLARED","message":"no inbox","fix":"declare one","details":{"app":"crm"}}}`, nil,
			output.New("INBOX_NOT_DECLARED", "no inbox", "declare one", map[string]any{"app": "crm"})},
		{"error body without a code", 404, `{"error":{"message":"no inbox"}}`, nil,
			output.New("DEV_NOT_RUNNING", url+" answered 404, not the stub's inbox.", check, map[string]any{"url": url, "status": 404})},
		{"server error as text", 500, "boom", nil,
			output.New("DEV_NOT_RUNNING", url+" answered 500, not the stub's inbox.", check, map[string]any{"url": url, "status": 500})},
		{"redirect", 301, "", nil,
			output.New("DEV_NOT_RUNNING", url+" answered 301, not the stub's inbox.", check, map[string]any{"url": url, "status": 301})},
		{"success that is not json", 200, "<html>", nil,
			output.New("DEV_NOT_RUNNING", url+" did not answer as the stub's inbox does.", check, map[string]any{"url": url})},
		{"success with null", 200, "null", map[string]any{}, nil},
	}
	for _, c := range cases {
		got, err := stubReply(url, c.status, []byte(c.body))
		if !reflect.DeepEqual(got, c.want) || !reflect.DeepEqual(err, c.err) {
			t.Errorf("%s: got %v %+v, want %v %+v", c.name, got, err, c.want, c.err)
		}
	}
}

func TestStubDown(t *testing.T) {
	got := stubDown("http://127.0.0.1:3001/x", errors.New("connection refused"))
	want := output.New("DEV_NOT_RUNNING", "Nothing answered at http://127.0.0.1:3001/x: connection refused",
		"Start the app with whisk dev in another terminal, or pass --port with the port it was started on.", map[string]any{"url": "http://127.0.0.1:3001/x"})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestPrintInboxNotOnPlan(t *testing.T) {
	in := api.Inbox{Declared: true, Available: true, Address: "crm.acme@in.whisk.run", Handler: "/inbound/email"}
	var b strings.Builder
	(&session{}).printBlocks(&b, inboxBlocks(in, time.Local))
	if !strings.Contains(b.String(), "does not include an inbox") || !strings.Contains(b.String(), "Team and above") {
		t.Errorf("not on the plan:\n%s", b.String())
	}
	b.Reset()
	in.Included = true
	(&session{}).printBlocks(&b, inboxBlocks(in, time.Local))
	if strings.Contains(b.String(), "does not include") {
		t.Errorf("on the plan:\n%s", b.String())
	}
}
