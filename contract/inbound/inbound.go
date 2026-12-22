package inbound

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
)

const (
	PlanFeature = "inbox"
	Allowance   = "emails_received_per_day"
)

const (
	MaxMessageBytes = 25 << 20
	MaxAttachments  = 50
	MaxBodyBytes    = 1 << 20
	PerMinute       = 30
	PerDay          = 1000
	PastAllowance   = 4
	BytesPerDay     = 1 << 30
	MaxApps         = 5
)

const (
	ReasonTooLarge         = "too_large"
	ReasonRateLimited      = "rate_limited"
	ReasonDailyBytes       = "daily_size_limit"
	ReasonSenderNotAllowed = "sender_not_allowed"
	ReasonUnreadable       = "unreadable"
	ReasonPaused           = "business_paused"
	ReasonNotOnPlan        = "not_on_plan"
)

func Dropped(reason string) bool {
	switch reason {
	case ReasonTooLarge, ReasonRateLimited, ReasonDailyBytes, ReasonSenderNotAllowed, ReasonUnreadable, ReasonPaused, ReasonNotOnPlan:
		return true
	}
	return false
}

const SourceName = manifest.InboxSource

const Preset = "email"

func Address(app, org, domain string) string {
	return app + "." + org + "@" + strings.ToLower(domain)
}

type Target struct {
	Address  string
	Org, App string
	Domain   string
	Tag      string
	Name     string
	Label    string
}

func Route(recipients []string, receiving string) []Target {
	domain := strings.ToLower(strings.TrimSuffix(receiving, "."))
	routed := over.Flat(recipients, func(r string) []Target {
		if t, ok := route(addressOf(r), domain); ok {
			return []Target{t}
		}
		return nil
	})
	return append([]Target{}, over.KeepAt(routed, func(i int, t Target) bool {
		return !slices.ContainsFunc(routed[:i], func(o Target) bool { return o.Address == t.Address })
	})...)
}

func route(addr, receiving string) (Target, bool) {
	at := strings.LastIndexByte(addr, '@')
	if at <= 0 || at == len(addr)-1 {
		return Target{}, false
	}
	domain := addr[at+1:]
	local, tag, _ := strings.Cut(addr[:at], "+")
	if domain != receiving {
		return Target{Address: addr, Tag: tag, Domain: domain, Name: local}, true
	}
	parts := strings.Split(local, ".")
	slugs := !slices.ContainsFunc(parts, func(p string) bool { return !IsSlug(p) })
	switch {
	case slugs && len(parts) == 2:
		return Target{Address: addr, Tag: tag, App: parts[0], Org: parts[1]}, true
	case slugs && len(parts) == 3:
		return Target{Address: addr, Tag: tag, Name: parts[0], App: parts[1], Org: parts[2]}, true
	}
	return Target{}, false
}

func addressOf(s string) string {
	inside, _, _ := strings.Cut(s[strings.LastIndexByte(s, '<')+1:], ">")
	return strings.ToLower(strings.TrimSpace(inside))
}

func IsSlug(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.HasSuffix(s, "-") &&
		!strings.ContainsFunc(s, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' })
}

func Allowed(allow []string, from, dmarc string) bool {
	addr := addressOf(from)
	at := strings.LastIndexByte(addr, '@')
	switch {
	case len(allow) == 0:
		return true
	case strings.EqualFold(dmarc, "fail"), at <= 0:
		return false
	}
	return slices.ContainsFunc(allow, func(raw string) bool {
		a := strings.ToLower(strings.TrimSpace(raw))
		return a == addr || (strings.HasPrefix(a, "@") && a == addr[at:])
	})
}

func DayLimit(allowance int64, billsPast bool) int {
	switch {
	case allowance <= 0:
		return PerDay
	case billsPast:
		return int(allowance) * PastAllowance
	}
	return int(allowance)
}

type Counts struct {
	LastMinute int
	Today      int
	BytesToday int64
}

type Admission struct {
	Bytes     int64
	From      string
	DMARC     string
	AllowFrom []string
	Paused    bool
	NotOnPlan bool
	PerDay    int
	Counts    Counts
}

func Admit(a Admission) string {
	switch {
	case a.Bytes > MaxMessageBytes:
		return ReasonTooLarge
	case a.Paused:
		return ReasonPaused
	case a.NotOnPlan:
		return ReasonNotOnPlan
	case !Allowed(a.AllowFrom, a.From, a.DMARC):
		return ReasonSenderNotAllowed
	case a.Counts.LastMinute >= PerMinute, a.Counts.Today >= cmp.Or(a.PerDay, PerDay):
		return ReasonRateLimited
	case a.Counts.BytesToday+a.Bytes > BytesPerDay:
		return ReasonDailyBytes
	}
	return ""
}

type File struct {
	UploadID    string `json:"upload_id"`
	Key         string `json:"key"`
	Bytes       int64  `json:"bytes"`
	ContentType string `json:"content_type"`
}

type AttachmentFile struct {
	File
	Filename  string `json:"filename"`
	ContentID string `json:"content_id,omitempty"`
	Inline    bool   `json:"inline"`
}

type Delivery struct {
	MessageID          string            `json:"message_id"`
	From               string            `json:"from"`
	FromAddress        string            `json:"from_address"`
	To                 []string          `json:"to"`
	Cc                 []string          `json:"cc"`
	ReplyTo            string            `json:"reply_to,omitempty"`
	Recipient          string            `json:"recipient"`
	Tag                string            `json:"tag,omitempty"`
	Name               string            `json:"name,omitempty"`
	Label              string            `json:"label,omitempty"`
	Subject            string            `json:"subject"`
	Date               *time.Time        `json:"date,omitempty"`
	InReplyTo          string            `json:"in_reply_to,omitempty"`
	References         []string          `json:"references"`
	Text               string            `json:"text"`
	HTML               string            `json:"html"`
	TextTruncated      bool              `json:"text_truncated"`
	HTMLTruncated      bool              `json:"html_truncated"`
	Authentication     map[string]string `json:"authentication,omitempty"`
	Raw                File              `json:"raw"`
	Attachments        []AttachmentFile  `json:"attachments"`
	AttachmentsOmitted int               `json:"attachments_omitted,omitempty"`
	ReceivedAt         time.Time         `json:"received_at"`
}

func Build(m Message, t Target, raw File, files []File, auth map[string]string, receivedAt time.Time) Delivery {
	text, textTruncated := cut(m.Text, MaxBodyBytes)
	html, htmlTruncated := cut(m.HTML, MaxBodyBytes)
	return Delivery{
		MessageID: m.MessageID, From: m.From, FromAddress: addressOf(m.From), To: orEmpty(m.To), Cc: orEmpty(m.Cc),
		ReplyTo: m.ReplyTo, Recipient: t.Address, Tag: t.Tag, Name: t.Name, Label: t.Label, Subject: m.Subject, InReplyTo: m.InReplyTo,
		References: orEmpty(m.References), Raw: raw, Attachments: attachmentFiles(m.Attachments, files), ReceivedAt: receivedAt.UTC(),
		AttachmentsOmitted: max(len(m.Attachments)-len(files), 0),
		Date:               dateOf(m.Date), Text: text, TextTruncated: textTruncated, HTML: html, HTMLTruncated: htmlTruncated,
		Authentication: given(auth),
	}
}

func dateOf(sent time.Time) *time.Time {
	if sent.IsZero() {
		return nil
	}
	at := sent.UTC()
	return &at
}

func given(auth map[string]string) map[string]string {
	if len(auth) == 0 {
		return nil
	}
	return auth
}

func attachmentFiles(attachments []Attachment, files []File) []AttachmentFile {
	return over.MapAt(attachments[:min(len(attachments), len(files))], func(i int, a Attachment) AttachmentFile {
		return AttachmentFile{File: files[i], Filename: a.Filename, ContentID: a.ContentID, Inline: a.Inline}
	})
}

func cut(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	return s[:runeStart(s, n)], true
}

func runeStart(s string, n int) int {
	if n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		return runeStart(s, n-1)
	}
	return n
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
