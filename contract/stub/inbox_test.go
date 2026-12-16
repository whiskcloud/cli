package stub

import (
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/inbound"
)

const labMessage = "From: Lab <results@lab.example>\r\nTo: lab-results.dev+batch@in.localhost\r\nSubject: Batch 12\r\n" +
	"Message-ID: <b12@lab.example>\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n" +
	"--x\r\nContent-Type: text/plain\r\n\r\nResults attached.\r\n" +
	"--x\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"batch-12.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQK\r\n--x--\r\n"

func TestInboxTarget(t *testing.T) {
	fallback := inbound.Target{Address: "lab-results.dev@in.localhost"}
	msg, err := inbound.Parse([]byte(labMessage))
	if err != nil {
		t.Fatal(err)
	}
	got := inboxTarget(msg, "lab-results", fallback)
	if got.App != "lab-results" || got.Tag != "batch" || got.Address == "" {
		t.Errorf("a message to the app's address routes to it with its tag: %+v", got)
	}
	if got := inboxTarget(msg, "another-app", fallback); got != fallback {
		t.Errorf("a message for another app falls back to the stub's own address: %+v", got)
	}
	if got := inboxTarget(inbound.Message{To: []string{"someone@elsewhere.example"}}, "lab-results", fallback); got != fallback {
		t.Errorf("a message to nobody here falls back: %+v", got)
	}
	cc := inbound.Message{To: []string{"x@elsewhere.example"}, Cc: []string{"lab-results.dev@in.localhost"}}
	if got := inboxTarget(cc, "lab-results", fallback); got.App != "lab-results" {
		t.Errorf("a Cc counts: %+v", got)
	}
}

func TestInboxFileSpecs(t *testing.T) {
	atts := make([]inbound.Attachment, inbound.MaxAttachments+3)
	for i := range atts {
		atts[i] = inbound.Attachment{Filename: "a b.pdf", ContentType: "application/pdf", Content: []byte("x")}
	}
	if got := inboxFileSpecs(false, "01APP", "01EVT", []byte("raw"), atts); got == nil || len(got) != 0 {
		t.Errorf("a dropped message keeps nothing: %#v", got)
	}
	got := inboxFileSpecs(true, "01APP", "01EVT", []byte("raw"), atts)
	if len(got) != 1+inbound.MaxAttachments {
		t.Fatalf("the message and the first %d attachments: got %d", inbound.MaxAttachments, len(got))
	}
	if got[0].Key != "app/01APP/inbox/01EVT/message.eml" || got[0].ContentType != "message/rfc822" || string(got[0].Content) != "raw" {
		t.Errorf("raw = %+v", got[0])
	}
	if got[1].Key != "app/01APP/inbox/01EVT/1-"+inbound.SafeName("a b.pdf") || got[1].Filename != "a b.pdf" || strings.Contains(got[1].Key, " ") {
		t.Errorf("first attachment = %+v", got[1])
	}
	if got := inboxFileSpecs(true, "a", "e", nil, nil); len(got) != 1 {
		t.Errorf("a message with no attachments keeps only itself: %+v", got)
	}
}

func TestInboxDeliveryAndEvent(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	msg, err := inbound.Parse([]byte(labMessage))
	if err != nil {
		t.Fatal(err)
	}
	target := inbound.Target{Address: "lab-results.dev+batch@in.localhost", Tag: "batch"}
	kept := inboxDelivery(msg, target, []inbound.File{{UploadID: "r", Key: "k"}, {UploadID: "a1", Key: "k1"}}, at)
	if kept.Raw.UploadID != "r" || len(kept.Attachments) != 1 || kept.Attachments[0].UploadID != "a1" || kept.Subject != "Batch 12" || kept.FromAddress != "results@lab.example" || kept.Tag != "batch" {
		t.Errorf("delivery = %+v", kept)
	}
	dropped := inboxDelivery(msg, target, nil, at)
	if dropped.Raw.UploadID != "" || len(dropped.Attachments) != 0 || dropped.AttachmentsOmitted != 1 {
		t.Errorf("a dropped delivery names no files: %+v", dropped)
	}
	if evt := inboxEvent("01E", at, "", []byte("{}")); evt.DeliveryStatus != "queued" || !evt.Verified || evt.Source != inbound.SourceName || evt.Reason != "" || evt.BodyText != "{}" {
		t.Errorf("event = %+v", evt)
	}
	if evt := inboxEvent("01E", at, inbound.ReasonSenderNotAllowed, []byte("{}")); evt.DeliveryStatus != "skipped" || evt.Reason != inbound.ReasonSenderNotAllowed || !inbound.Dropped(evt.Reason) {
		t.Errorf("a dropped event = %+v", evt)
	}
	if a := inboxDroppedAnswer("01E", "sender_not_allowed"); a["delivered"] != false || a["reason"] != "sender_not_allowed" {
		t.Errorf("dropped answer = %v", a)
	}
	if a := inboxDeliveredAnswer("01E", target, kept); a["delivered"] != true || a["recipient"] != target.Address {
		t.Errorf("delivered answer = %v", a)
	}
	if !admittedMail("") || admittedMail(inbound.ReasonTooLarge) {
		t.Error("a message is kept when nothing refuses it")
	}
	allow := inbound.Admit(inbound.Admission{Bytes: int64(len(labMessage)), From: msg.From, AllowFrom: []string{"@lab.example"}})
	spam := inbound.Admit(inbound.Admission{Bytes: int64(len(labMessage)), From: "x@spam.example", AllowFrom: []string{"@lab.example"}})
	if allow != "" || spam != inbound.ReasonSenderNotAllowed {
		t.Errorf("admission: %q, %q", allow, spam)
	}
}

func TestStoredFilesAndBodies(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	f := storedFileOf(fileSpec{Key: "k", Filename: "a.pdf", Content: []byte("abc")}, "01F", at)
	if f.ContentType != "application/octet-stream" || f.Bytes != 3 || f.Status != "clean" || f.Visibility != "private" || f.AuthorisedBy != "platform" || string(f.content) != "abc" {
		t.Errorf("file = %+v", f)
	}
	if got := storedFileOf(fileSpec{ContentType: "message/rfc822"}, "01G", at); got.ContentType != "message/rfc822" {
		t.Errorf("a given type stays: %+v", got)
	}
	ans := fileAnswer(f, "http://api.test")
	if ans.URL != "http://api.test/v1/stub/files/01F" || ans.content != nil || ans.ID != "01F" || f.URL != "" {
		t.Errorf("answer = %+v", ans)
	}
	for _, b := range []struct{ code, fix string }{
		{inboxNotDeclaredBody().Error.Code, inboxNotDeclaredBody().Error.Fix},
		{notAMessageBody().Error.Code, notAMessageBody().Error.Fix},
		{uploadMissingBody("01F").Error.Code, uploadMissingBody("01F").Error.Fix},
		{fileMissingBody("01F").Error.Code, fileMissingBody("01F").Error.Fix},
	} {
		if b.code == "" || b.fix == "" {
			t.Errorf("a refusal lacks its code or fix: %+v", b)
		}
	}
	if inboxNotDeclaredBody().Error.Code != "INBOX_NOT_DECLARED" {
		t.Error("the inbox-not-declared code is stable")
	}
	if _, err := inbound.Parse([]byte("\x00")); err == nil {
		t.Error("a body with no header is not a message")
	}
}
