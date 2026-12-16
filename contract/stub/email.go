package stub

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/mailattach"
)

type sentMail struct {
	ID          string     `json:"id"`
	To          []string   `json:"to"`
	From        string     `json:"from,omitempty"`
	ReplyTo     string     `json:"reply_to,omitempty"`
	Subject     string     `json:"subject"`
	HTML        string     `json:"html,omitempty"`
	Text        string     `json:"text,omitempty"`
	Attachments []sentFile `json:"attachments"`
	SentAt      time.Time  `json:"sent_at"`
}

type sentFile struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	ContentID   string `json:"content_id,omitempty"`
	StorageKey  string `json:"storage_key,omitempty"`
	Bytes       int    `json:"bytes"`
	SHA256      string `json:"sha256"`
}

const maxSent = 200

type sendRequest struct {
	To          any                        `json:"to"`
	From        string                     `json:"from"`
	Subject     string                     `json:"subject"`
	HTML        string                     `json:"html"`
	Text        string                     `json:"text"`
	ReplyTo     string                     `json:"reply_to"`
	Attachments []apitypes.EmailAttachment `json:"attachments"`
}

const keptDetail = "whisk dev kept this message rather than sending it; on Whisk the status moves on as the provider reports"

func emailSendAnswer(m *sentMail, found bool, id string) (apitypes.EmailSend, *werrors.Body) {
	if !found || strings.Contains(id, "/") {
		b := werrors.New("EMAIL_SEND_NOT_FOUND", fmt.Sprintf("whisk dev took no message with id %s.", id),
			"Send the id POST …/email/send answered in this whisk dev run; the stub keeps its last 200 messages in memory.",
			map[string]any{"id": id})
		return apitypes.EmailSend{}, &b
	}
	return apitypes.EmailSend{ID: m.ID, Status: apitypes.EmailSendSent, Detail: keptDetail, UpdatedAt: m.SentAt,
		Events: []apitypes.EmailSendEvent{{Status: apitypes.EmailSendSent, At: m.SentAt}}}, nil
}

func tooLargeBody() werrors.Body {
	return werrors.New(mailattach.CodeTooLarge, fmt.Sprintf("The message is over %d MB; attachments may hold %d MB together.", mailattach.MaxRequestBytes>>20, mailattach.MaxBytes>>20),
		"Send smaller files, fewer of them, or a link to the file in storage instead of the file.", map[string]any{"limit_bytes": mailattach.MaxBytes})
}

func messageProblem(why string) *werrors.Body {
	if why == "" {
		return nil
	}
	b := werrors.New("INVALID_REQUEST", why, "Send to (an address or a list of up to 20), a subject, and html, text or both.", nil)
	return &b
}

func attachmentProblem(p mailattach.Problem) (int, werrors.Body) {
	status := map[string]int{mailattach.CodeInvalid: 400, mailattach.CodeTooLarge: 413, mailattach.CodeBlocked: 422, mailattach.CodeNotFound: 404}[p.Code]
	return cmp.Or(status, 503), werrors.New(p.Code, p.Message, p.Fix, p.Details)
}

func sentFilesOf(files []mailattach.File) []sentFile {
	return slices.Collect(func(yield func(sentFile) bool) {
		for _, f := range files {
			sum := sha256.Sum256(f.Content)
			if !yield(sentFile{Filename: f.Filename, ContentType: f.ContentType, ContentID: f.ContentID,
				StorageKey: f.StorageKey, Bytes: len(f.Content), SHA256: hex.EncodeToString(sum[:])}) {
				return
			}
		}
	})
}

func sentMailOf(req sendRequest, to []string, files []mailattach.File, id string, at time.Time) sentMail {
	return sentMail{ID: id, To: to, From: req.From, ReplyTo: req.ReplyTo, Subject: req.Subject, HTML: req.HTML, Text: req.Text,
		Attachments: append([]sentFile{}, sentFilesOf(files)...), SentAt: at}
}

func attachmentLabels(files []mailattach.File) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, f := range files {
			label := f.Filename
			if f.Inline() {
				label += " inline cid:" + f.ContentID
			}
			if !yield(label) {
				return
			}
		}
	})
}

func sentMailLine(m sentMail, files []mailattach.File) string {
	line := fmt.Sprintf("email %s to %s: %q (kept here, not sent)", m.ID, strings.Join(m.To, ", "), m.Subject)
	if names := attachmentLabels(files); len(names) > 0 {
		line += "; attachments: " + strings.Join(names, ", ")
	}
	return line
}

func checkMessage(req sendRequest) ([]string, string) {
	var to []string
	switch v := req.To.(type) {
	case string:
		if v != "" {
			to = []string{v}
		}
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, "A recipient is not an address."
			}
			to = append(to, s)
		}
	}
	switch {
	case len(to) == 0:
		return nil, "The message names no recipient."
	case len(to) > 20:
		return nil, fmt.Sprintf("A message may name 20 recipients; this one names %d.", len(to))
	case req.Subject == "":
		return nil, "The message has no subject."
	case req.HTML == "" && req.Text == "":
		return nil, "The message has no body."
	}
	for _, addr := range append(append([]string{}, to...), req.From, req.ReplyTo) {
		if addr == "" {
			continue
		}
		if _, err := mail.ParseAddress(addr); err != nil || strings.ContainsAny(addr, "\r\n") {
			return nil, fmt.Sprintf("%q is not an email address.", addr)
		}
	}
	return to, ""
}

func (s *stub) env(name string) string {
	for _, kv := range s.extraEnv {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v
		}
	}
	return ""
}

var (
	errObjectMissing  = errors.New("no such object")
	errObjectTooLarge = errors.New("the object is larger than the room left")
)

func objectAddress(endpoint, bucket, key string) (string, error) {
	if strings.TrimRight(endpoint, "/") == "" || bucket == "" {
		return "", errObjectMissing
	}
	return strings.TrimRight(endpoint, "/") + "/" + bucket + "/" + escapeKey(key), nil
}

func objectVerdict(status int, statusText string, length, room int64) (int64, error) {
	switch {
	case status == http.StatusNotFound:
		return 0, errObjectMissing
	case status/100 != 2:
		return 0, fmt.Errorf("storage answered %s", statusText)
	case length > room:
		return length, errObjectTooLarge
	}
	return 0, nil
}

func bodyVerdict(n int, room int64) (int64, error) {
	if int64(n) > room {
		return int64(n), errObjectTooLarge
	}
	return int64(n), nil
}

func readProblem(err error, i int, f mailattach.File, held []mailattach.File, size int64) *mailattach.Problem {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errObjectMissing):
		return &mailattach.Problem{Code: mailattach.CodeNotFound,
			Message: fmt.Sprintf("Attachment %s names %s, which the app's storage does not hold.", f.Filename, f.StorageKey),
			Fix:     "Send the key of a file the app wrote, its WHISK_STORAGE_PREFIX followed by its name, or send the file itself as content.",
			Details: map[string]any{"attachment": i, "filename": f.Filename, "storage_key": f.StorageKey}}
	case errors.Is(err, errObjectTooLarge):
		return mailattach.TooLarge(mailattach.Total(held) + size)
	}
	return &mailattach.Problem{Code: "PLATFORM_UNAVAILABLE", Message: "The attachment could not be read from local storage: " + err.Error(),
		Fix: "Check that whisk dev's storage container is running, then send again."}
}

func withFileContent(files []mailattach.File, at int, content []byte) []mailattach.File {
	return slices.Collect(func(yield func(mailattach.File) bool) {
		for i, f := range files {
			if i == at {
				f = mailattach.File{Filename: f.Filename, ContentType: f.ContentType, ContentID: f.ContentID, StorageKey: f.StorageKey, Content: content}
			}
			if !yield(f) {
				return
			}
		}
	})
}

func filesUnless(files []mailattach.File, p *mailattach.Problem) []mailattach.File {
	if p != nil {
		return nil
	}
	return files
}

func objectBody(body []byte, over error) []byte {
	if over != nil {
		return nil
	}
	return body
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func escapeKey(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = s3Escape(p)
	}
	return strings.Join(parts, "/")
}

func s3Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func signV4(req *http.Request, accessKey, secretKey, region string, now time.Time) {
	const payload = "UNSIGNED-PAYLOAD"
	amzDate, day := now.Format("20060102T150405Z"), now.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payload)
	host := req.URL.Host
	canonical := strings.Join([]string{req.Method, req.URL.EscapedPath(), "",
		"host:" + host, "x-amz-content-sha256:" + payload, "x-amz-date:" + amzDate, "",
		"host;x-amz-content-sha256;x-amz-date", payload}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	hm := func(key []byte, msg string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(msg))
		return m.Sum(nil)
	}
	k := hm(hm(hm(hm([]byte("AWS4"+secretKey), day), region), "s3"), "aws4_request")
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+accessKey+"/"+scope+
		", SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature="+hex.EncodeToString(hm(k, toSign)))
}
