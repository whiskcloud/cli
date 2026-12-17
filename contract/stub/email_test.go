package stub

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/mailattach"
)

func TestCheckMessage(t *testing.T) {
	many := make([]any, 21)
	for i := range many {
		many[i] = "a@acme.example"
	}
	for _, tc := range []struct {
		name string
		req  sendRequest
		to   []string
		why  string
	}{
		{"one address", sendRequest{To: "ana@acme.example", Subject: "s", Text: "t"}, []string{"ana@acme.example"}, ""},
		{"a list", sendRequest{To: []any{"ana@acme.example", "bo@acme.example"}, Subject: "s", HTML: "<p>t</p>"}, []string{"ana@acme.example", "bo@acme.example"}, ""},
		{"a named address", sendRequest{To: "Ana <ana@acme.example>", From: "Shop <shop@acme.example>", ReplyTo: "r@acme.example", Subject: "s", Text: "t"}, []string{"Ana <ana@acme.example>"}, ""},
		{"no recipient", sendRequest{Subject: "s", Text: "t"}, nil, "The message names no recipient."},
		{"an empty recipient", sendRequest{To: "", Subject: "s", Text: "t"}, nil, "The message names no recipient."},
		{"a recipient that is not text", sendRequest{To: []any{1}, Subject: "s", Text: "t"}, nil, "A recipient is not an address."},
		{"an empty recipient in a list", sendRequest{To: []any{""}, Subject: "s", Text: "t"}, nil, "A recipient is not an address."},
		{"too many", sendRequest{To: many, Subject: "s", Text: "t"}, nil, "A message may name 20 recipients; this one names 21."},
		{"no subject", sendRequest{To: "ana@acme.example", Text: "t"}, nil, "The message has no subject."},
		{"no body", sendRequest{To: "ana@acme.example", Subject: "s"}, nil, "The message has no body."},
		{"not an address", sendRequest{To: "ana", Subject: "s", Text: "t"}, nil, `"ana" is not an email address.`},
		{"a bad sender", sendRequest{To: "ana@acme.example", From: "nope", Subject: "s", Text: "t"}, nil, `"nope" is not an email address.`},
		{"a header injected", sendRequest{To: "ana@acme.example\r\nBcc: x@y.example", Subject: "s", Text: "t"}, nil, "is not an email address."},
	} {
		to, why := checkMessage(tc.req)
		if !strings.Contains(why, tc.why) || (tc.why == "") != (why == "") || strings.Join(to, "|") != strings.Join(tc.to, "|") {
			t.Errorf("%s: checkMessage = %v, %q; want %v, %q", tc.name, to, why, tc.to, tc.why)
		}
	}
	if messageProblem("") != nil {
		t.Error("no complaint, no problem")
	}
	if b := messageProblem("The message has no subject."); b == nil || b.Error.Code != "INVALID_REQUEST" || b.Error.Fix == "" || b.Error.Message != "The message has no subject." {
		t.Errorf("messageProblem = %+v", b)
	}
	if b := tooLargeBody(); b.Error.Code != mailattach.CodeTooLarge || b.Error.Fix == "" || !strings.Contains(b.Error.Message, "16 MB") {
		t.Errorf("tooLargeBody = %+v", b.Error)
	}
}

func TestAttachmentProblem(t *testing.T) {
	for code, want := range map[string]int{
		mailattach.CodeInvalid:  400,
		mailattach.CodeTooLarge: 413,
		mailattach.CodeBlocked:  422,
		mailattach.CodeNotFound: 404,
		"PLATFORM_UNAVAILABLE":  503,
		"SOMETHING_ELSE":        503,
	} {
		status, body := attachmentProblem(mailattach.Problem{Code: code, Message: "m", Fix: "f", Details: map[string]any{"k": 1}})
		if status != want || body.Error.Code != code || body.Error.Message != "m" || body.Error.Fix != "f" || body.Error.Details["k"] != 1 {
			t.Errorf("%s: %d %+v, want status %d", code, status, body.Error, want)
		}
	}
}

func TestSentMailAndItsLine(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	files := []mailattach.File{
		{Filename: "report.pdf", ContentType: "application/pdf", Content: []byte("%PDF-1.7 report")},
		{Filename: "logo.png", ContentType: "image/png", ContentID: "logo", Content: []byte("\x89PNG logo")},
		{Filename: "october.pdf", ContentType: "application/pdf", StorageKey: "notes/reports/october 2026.pdf", Content: []byte("stored")},
	}
	m := sentMailOf(sendRequest{From: "shop@acme.example", ReplyTo: "r@acme.example", Subject: "Your report", HTML: "<p>x</p>", Text: "x"}, []string{"ana@acme.example"}, files, "01M", at)
	if m.ID != "01M" || !m.SentAt.Equal(at) || m.From != "shop@acme.example" || m.Subject != "Your report" || len(m.Attachments) != 3 {
		t.Fatalf("mail = %+v", m)
	}
	got := m.Attachments
	if got[0].ContentType != "application/pdf" || got[0].SHA256 == "" || got[0].Bytes != len("%PDF-1.7 report") || got[1].ContentID != "logo" || got[2].StorageKey == "" || got[2].Bytes != len("stored") {
		t.Errorf("attachments = %+v", got)
	}
	if line := sentMailLine(m, files); !strings.Contains(line, `email 01M to ana@acme.example: "Your report" (kept here, not sent)`) ||
		!strings.Contains(line, "attachments: report.pdf, logo.png inline cid:logo, october.pdf") {
		t.Errorf("line = %q", line)
	}
	plain := sentMailOf(sendRequest{Subject: "s", Text: "t"}, []string{"a@b.example", "c@d.example"}, nil, "01N", at)
	if plain.Attachments == nil || len(plain.Attachments) != 0 {
		t.Errorf("no files is an empty list, not null: %#v", plain.Attachments)
	}
	if line := sentMailLine(plain, nil); strings.Contains(line, "attachments") || !strings.Contains(line, "a@b.example, c@d.example") {
		t.Errorf("line = %q", line)
	}
}

func TestEmailSendAnswer(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	m := &sentMail{ID: "01M", SentAt: at}
	got, missing := emailSendAnswer(m, true, "01M")
	if missing != nil || got.ID != "01M" || got.Status != apitypes.EmailSendSent || got.Detail == "" || !got.UpdatedAt.Equal(at) ||
		len(got.Events) != 1 || got.Events[0].Status != apitypes.EmailSendSent || !got.Events[0].At.Equal(got.UpdatedAt) {
		t.Fatalf("answer = %+v, %v", got, missing)
	}
	for _, tc := range []struct {
		name  string
		m     *sentMail
		found bool
		id    string
	}{
		{"unknown", nil, false, "01UNKNOWN"},
		{"a path after a real id", m, true, "01M/x"},
	} {
		_, missing := emailSendAnswer(tc.m, tc.found, tc.id)
		if missing == nil || missing.Error.Code != "EMAIL_SEND_NOT_FOUND" || missing.Error.Fix == "" || missing.Error.Details["id"] != tc.id {
			t.Errorf("%s: missing = %+v", tc.name, missing)
		}
	}
}

func TestStorageReading(t *testing.T) {
	if _, err := objectAddress("", "whisk", "k"); !errors.Is(err, errObjectMissing) {
		t.Errorf("no endpoint: %v", err)
	}
	if _, err := objectAddress("http://s3.test", "", "k"); !errors.Is(err, errObjectMissing) {
		t.Errorf("no bucket: %v", err)
	}
	if got, err := objectAddress("http://s3.test/", "whisk", "notes/reports/october 2026.pdf"); err != nil || got != "http://s3.test/whisk/notes/reports/october%202026.pdf" {
		t.Errorf("address = %q, %v", got, err)
	}
	for _, tc := range []struct {
		name         string
		status       int
		length, room int64
		size         int64
		err          error
		message      string
	}{
		{"found", 200, 10, 100, 0, nil, ""},
		{"found, length unknown", 200, -1, 100, 0, nil, ""},
		{"missing", 404, 0, 100, 0, errObjectMissing, ""},
		{"forbidden", 403, 0, 100, 0, nil, "storage answered 403 Forbidden"},
		{"too large", 200, 101, 100, 101, errObjectTooLarge, ""},
	} {
		size, err := objectVerdict(tc.status, strconv.Itoa(tc.status)+" "+http.StatusText(tc.status), tc.length, tc.room)
		if tc.message != "" {
			if err == nil || err.Error() != tc.message {
				t.Errorf("%s: err = %v", tc.name, err)
			}
			continue
		}
		if size != tc.size || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
			t.Errorf("%s: objectVerdict = %d, %v; want %d, %v", tc.name, size, err, tc.size, tc.err)
		}
	}
	if n, err := bodyVerdict(100, 100); n != 100 || err != nil {
		t.Errorf("a body that fits: %d, %v", n, err)
	}
	if n, err := bodyVerdict(101, 100); n != 101 || !errors.Is(err, errObjectTooLarge) {
		t.Errorf("a body over the room: %d, %v", n, err)
	}
	if objectBody([]byte("x"), errObjectTooLarge) != nil || string(objectBody([]byte("x"), nil)) != "x" {
		t.Error("an oversize body is dropped")
	}
}

func TestReadProblem(t *testing.T) {
	f := mailattach.File{Filename: "a.pdf", StorageKey: "notes/a.pdf"}
	held := []mailattach.File{{Filename: "x", Content: make([]byte, 100)}, f}
	if readProblem(nil, 1, f, held, 0) != nil {
		t.Error("no error, no problem")
	}
	missing := readProblem(errObjectMissing, 1, f, held, 0)
	if missing == nil || missing.Code != mailattach.CodeNotFound || missing.Fix == "" || missing.Details["attachment"] != 1 || missing.Details["storage_key"] != "notes/a.pdf" {
		t.Errorf("missing = %+v", missing)
	}
	large := readProblem(errObjectTooLarge, 1, f, held, mailattach.MaxBytes)
	if large == nil || large.Code != mailattach.CodeTooLarge {
		t.Errorf("too large = %+v", large)
	}
	down := readProblem(errors.New("connection refused"), 1, f, held, 0)
	if down == nil || down.Code != "PLATFORM_UNAVAILABLE" || !strings.Contains(down.Message, "connection refused") || down.Fix == "" {
		t.Errorf("down = %+v", down)
	}
}

func TestFileContentAndSigning(t *testing.T) {
	files := []mailattach.File{{Filename: "a", StorageKey: "k"}, {Filename: "b"}}
	got := withFileContent(files, 0, []byte("body"))
	if string(got[0].Content) != "body" || got[0].StorageKey != "k" || got[1].Content != nil || files[0].Content != nil {
		t.Errorf("withFileContent = %+v from %+v", got, files)
	}
	if filesUnless(files, nil) == nil || filesUnless(files, &mailattach.Problem{}) != nil {
		t.Error("a problem drops the files")
	}
	if escapeKey("october 2026.pdf") != "october%202026.pdf" || escapeKey("a-b_c.d~e") != "a-b_c.d~e" || escapeKey("notes/a b/c") != "notes/a%20b/c" {
		t.Error("keys are escaped the way S3 wants")
	}
	req, _ := http.NewRequest(http.MethodGet, "http://s3.test/whisk/k", nil)
	signV4(req, "whisk", "whiskwhisk", "local", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	if !strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=whisk/20261201/local/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=") ||
		req.Header.Get("X-Amz-Date") != "20261201T090000Z" || req.Header.Get("X-Amz-Content-Sha256") != "UNSIGNED-PAYLOAD" {
		t.Errorf("signed headers: %v", req.Header)
	}
	if orDefault("", "us-east-1") != "us-east-1" || orDefault("local", "us-east-1") != "local" {
		t.Error("orDefault")
	}
}
