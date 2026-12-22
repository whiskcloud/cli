package stub

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/inbound"
	"github.com/whisk-run/contract/over"
)

const stubDomain = "in.localhost"

type stubFile struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	Filename     string    `json:"filename"`
	Bytes        int64     `json:"bytes"`
	ContentType  string    `json:"content_type"`
	Status       string    `json:"status"`
	AuthorisedBy string    `json:"authorised_by"`
	AuthorisedAt time.Time `json:"authorised_at"`
	Visibility   string    `json:"visibility"`
	URL          string    `json:"url,omitempty"`
	content      []byte
}

func (s *stub) inboxAddress() string { return inbound.Address(s.manifest.Name, "dev", stubDomain) }

type fileSpec struct {
	Key, Filename, ContentType string
	Content                    []byte
}

func inboxNotDeclaredBody() werrors.Body {
	return werrors.New("INBOX_NOT_DECLARED", "This app declares no inbox, so it receives no email.",
		"Add inbox: with handler: /inbound/email (or the route of your choice) to whisk.yaml and restart whisk dev.", nil)
}

func messageUnreadBody(err error) werrors.Body {
	return werrors.New("INVALID_REQUEST", "The message could not be read: "+err.Error(), "POST the raw message (an .eml file) as the body.", nil)
}

func notAMessageBody() werrors.Body {
	return werrors.New("INVALID_REQUEST", "The body is not an email message: it has no header.",
		"POST a raw message, such as an .eml file saved from a mail client, with From, To and Subject headers.", nil)
}

func inboxTarget(msg inbound.Message, app string, fallback inbound.Target) inbound.Target {
	routed := inbound.Route(slices.Concat(msg.To, msg.Cc), stubDomain)
	at := slices.IndexFunc(routed, func(t inbound.Target) bool { return t.App == app })
	if at < 0 {
		return fallback
	}
	return routed[at]
}

func inboxFileSpecs(kept bool, appID, eventID string, raw []byte, attachments []inbound.Attachment) []fileSpec {
	if !kept {
		return []fileSpec{}
	}
	prefix := "app/" + appID + "/inbox/" + eventID + "/"
	message := fileSpec{Key: prefix + "message.eml", Filename: "message.eml", ContentType: "message/rfc822", Content: raw}
	rest := over.MapAt(attachments[:min(len(attachments), inbound.MaxAttachments)], func(i int, att inbound.Attachment) fileSpec {
		return fileSpec{Key: fmt.Sprintf("%s%d-%s", prefix, i+1, inbound.SafeName(att.Filename)), Filename: att.Filename, ContentType: att.ContentType, Content: att.Content}
	})
	return slices.Concat([]fileSpec{message}, rest)
}

func inboxDelivery(msg inbound.Message, target inbound.Target, files []inbound.File, at time.Time) inbound.Delivery {
	if len(files) == 0 {
		return inbound.Build(msg, target, inbound.File{}, nil, nil, at)
	}
	return inbound.Build(msg, target, files[0], files[1:], nil, at)
}

func inboxEvent(id string, at time.Time, reason string, body []byte) webhookEvent {
	return webhookEvent{ID: id, Source: inbound.SourceName, ReceivedAt: at, Headers: map[string]string{"Content-Type": "application/json"},
		Verified: true, DeliveryStatus: inboxStatus(reason), Reason: reason, Body: body, BodyText: string(body)}
}

func inboxStatus(reason string) string {
	if reason != "" {
		return "skipped"
	}
	return "queued"
}

func inboxDroppedAnswer(id, reason string) map[string]any {
	return map[string]any{"id": id, "delivered": false, "reason": reason}
}

func inboxDeliveredAnswer(id string, target inbound.Target, d inbound.Delivery) map[string]any {
	return map[string]any{"id": id, "delivered": true, "recipient": target.Address, "raw": d.Raw, "attachments": d.Attachments}
}

func storedFileOf(spec fileSpec, id string, at time.Time) stubFile {
	return stubFile{ID: id, Key: spec.Key, Filename: spec.Filename, Bytes: int64(len(spec.Content)), ContentType: cmp.Or(spec.ContentType, "application/octet-stream"),
		Status: "clean", AuthorisedBy: "platform", AuthorisedAt: at, Visibility: "private", content: spec.Content}
}

func fileAnswer(f stubFile, apiURL string) stubFile {
	return stubFile{ID: f.ID, Key: f.Key, Filename: f.Filename, Bytes: f.Bytes, ContentType: f.ContentType, Status: f.Status,
		AuthorisedBy: f.AuthorisedBy, AuthorisedAt: f.AuthorisedAt, Visibility: f.Visibility, URL: apiURL + "/v1/stub/files/" + f.ID}
}

func fileMissingBody(id string) werrors.Body {
	return werrors.New("NOT_FOUND", "No file "+id+" in this run.", "Read the link from GET .../uploads/<id> again.", nil)
}

func uploadMissingBody(id string) werrors.Body {
	return werrors.New("NOT_FOUND", "No upload "+id+" in this run.", "Use an upload_id from a delivery; the stub keeps files in memory until it stops.", nil)
}

func admittedMail(reason string) bool { return reason == "" }
