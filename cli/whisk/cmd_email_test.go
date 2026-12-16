package whisk

import (
	"reflect"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"
)

func TestHeldEmailBlocks(t *testing.T) {
	at := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	m := apitypes.HeldEmail{ID: "01HELD", Environment: "preview:shop", Held: []string{"buyer@example.com", "b@example.com"},
		From: "Acme <crm.acme@whisk.page>", Subject: "123456 is your sign-in code", Text: "Your code is 123456", HTML: "<p>x</p>", KeptAt: at}
	head := "From:    Acme <crm.acme@whisk.page>\nTo:      buyer@example.com, b@example.com (held, not sent)\nSubject: 123456 is your sign-in code\nPreview: preview:shop, 2026-12-04 03:00:00"
	withAttachments := m
	withAttachments.Attachments = 1
	noText := m
	noText.Text = ""
	for _, c := range []struct {
		name string
		m    apitypes.HeldEmail
		html bool
		want []reportBlock
	}{
		{"text", m, false, []reportBlock{{Text: head}, {Gap: true, Text: "Your code is 123456"}}},
		{"html", m, true, []reportBlock{{Text: head}, {Gap: true, Text: "<p>x</p>"}}},
		{"html only falls back", noText, false, []reportBlock{{Text: head}, {Gap: true, Text: "<p>x</p>"}}},
		{"attachments", withAttachments, false, []reportBlock{{Text: head + "\nAttachments: 1, not kept"}, {Gap: true, Text: "Your code is 123456"}}},
	} {
		if got := heldEmailBlocks(c.m, c.html, time.UTC); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v", c.name, got)
		}
	}
}

func TestHeldEmailsBlocks(t *testing.T) {
	at := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	item := apitypes.HeldEmail{ID: "01HELD", Environment: "preview:shop", Held: []string{"a@example.com"}, Subject: "Hi", KeptAt: at}
	for _, c := range []struct {
		name  string
		items []apitypes.HeldEmail
		want  []reportBlock
	}{
		{"none", nil, []reportBlock{{Text: "No preview has held any mail in the last 7 days."}}},
		{"some", []apitypes.HeldEmail{item}, []reportBlock{
			{Header: []string{"ID", "HELD", "PREVIEW", "TO", "SUBJECT"}, Rows: [][]string{{"01HELD", "2026-12-04 03:00:00", "preview:shop", "a@example.com", "Hi"}}},
			{Gap: true, Text: "Open one with whisk email held <id>."}}},
	} {
		if got := heldEmailsBlocks(c.items, time.UTC); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v", c.name, got)
		}
	}
}

func TestEmailSendBlocks(t *testing.T) {
	at := time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)
	events := []apitypes.EmailSendEvent{{Status: apitypes.EmailSendSent, At: at}, {Status: apitypes.EmailSendBounced, At: at.Add(2 * time.Minute)}}
	table := reportBlock{Gap: true, Header: []string{"AT", "STATUS"}, Rows: [][]string{{"2026-10-16 09:00:00", "sent"}, {"2026-10-16 09:02:00", "bounced"}}}
	for _, c := range []struct {
		name string
		send apitypes.EmailSend
		want []reportBlock
	}{
		{"bounced with detail", apitypes.EmailSend{ID: "re_1", Status: apitypes.EmailSendBounced, Detail: "Permanent 550", Events: events},
			[]reportBlock{{Text: "re_1 bounced: the receiving server refused it; stop mailing this address\nDetail: Permanent 550"}, table}},
		{"delivered no detail", apitypes.EmailSend{ID: "re_2", Status: apitypes.EmailSendDelivered, Events: events},
			[]reportBlock{{Text: "re_2 delivered: the receiving server accepted it (inbox or spam folder cannot be known)"}, table}},
		{"unknown status no events", apitypes.EmailSend{ID: "re_3", Status: "odd"},
			[]reportBlock{{Text: "re_3 odd"}}},
	} {
		if got := emailSendBlocks(c.send, time.UTC); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v", c.name, got)
		}
	}
}

func TestHeldTarget(t *testing.T) {
	for _, c := range []struct {
		args []string
		id   string
		one  bool
	}{{nil, "", false}, {[]string{"01HELD"}, "01HELD", true}} {
		if id, one := heldTarget(c.args); id != c.id || one != c.one {
			t.Errorf("%v: %q %v", c.args, id, one)
		}
	}
}
