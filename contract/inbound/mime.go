package inbound

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
)

type Message struct {
	MessageID   string
	From        string
	To          []string
	Cc          []string
	ReplyTo     string
	Subject     string
	Date        time.Time
	InReplyTo   string
	References  []string
	Text        string
	HTML        string
	Attachments []Attachment
}

type Attachment struct {
	Filename    string
	ContentType string
	ContentID   string
	Inline      bool
	Content     []byte
}

const (
	maxDepth = 10
	maxParts = 500
)

var ErrUnreadable = errors.New("inbound: the message has no readable header")

var words = &mime.WordDecoder{CharsetReader: charsetReader}

func Parse(raw []byte) (Message, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, ErrUnreadable
	}
	h := msg.Header
	m := Message{
		MessageID:  strings.TrimSpace(h.Get("Message-Id")),
		From:       decodeHeader(h.Get("From")),
		To:         addressList(h, "To"),
		Cc:         addressList(h, "Cc"),
		ReplyTo:    decodeHeader(h.Get("Reply-To")),
		Subject:    decodeHeader(h.Get("Subject")),
		InReplyTo:  strings.TrimSpace(h.Get("In-Reply-To")),
		References: strings.Fields(h.Get("References")),
	}
	if d, err := h.Date(); err == nil {
		m.Date = d
	}
	body, _ := io.ReadAll(msg.Body)
	r := reader{msg: &m}
	r.part(h, body, 0)
	return m, nil
}

type headers interface{ Get(string) string }

type reader struct {
	msg   *Message
	parts int
}

func (r *reader) part(h headers, body []byte, depth int) {
	r.parts++
	if r.parts > maxParts {
		return
	}
	ctype, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || ctype == "" {
		ctype, params = "text/plain", map[string]string{"charset": "us-ascii"}
	}
	disposition, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	if strings.HasPrefix(ctype, "multipart/") && depth < maxDepth {
		r.multipart(params["boundary"], body, depth)
		return
	}
	content := decodeTransfer(h.Get("Content-Transfer-Encoding"), body)
	filename := decodeHeader(firstNonEmpty(dparams["filename"], params["name"]))
	attached := disposition == "attachment" || filename != ""
	switch {
	case !attached && ctype == "text/plain" && r.msg.Text == "":
		r.msg.Text = toUTF8(content, params["charset"])
		return
	case !attached && ctype == "text/html" && r.msg.HTML == "":
		r.msg.HTML = toUTF8(content, params["charset"])
		return
	case !attached && strings.HasPrefix(ctype, "text/") && filename == "":
		if ctype == "text/plain" {
			r.msg.Text += "\n" + toUTF8(content, params["charset"])
			return
		}
	}
	if filename == "" {
		filename = defaultName(ctype, len(r.msg.Attachments)+1)
	}
	r.msg.Attachments = append(r.msg.Attachments, Attachment{
		Filename:    filename,
		ContentType: ctype,
		ContentID:   strings.Trim(strings.TrimSpace(h.Get("Content-Id")), "<>"),
		Inline:      disposition == "inline",
		Content:     content,
	})
}

func (r *reader) multipart(boundary string, body []byte, depth int) {
	if boundary == "" {
		return
	}
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		p, err := mr.NextRawPart()
		if err != nil {
			return
		}
		content, err := io.ReadAll(p)
		if err != nil {
			return
		}
		r.part(p.Header, content, depth+1)
		if r.parts > maxParts {
			return
		}
	}
}

func decodeTransfer(encoding string, body []byte) []byte {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, body)
		if out, err := base64.StdEncoding.AppendDecode(nil, clean); err == nil {
			return out
		}
		if out, err := base64.RawStdEncoding.AppendDecode(nil, bytes.TrimRight(clean, "=")); err == nil {
			return out
		}
		return body
	case "quoted-printable":
		return unquoted(body)
	}
	return body
}

func toUTF8(b []byte, charset string) string {
	charset = strings.ToLower(strings.TrimSpace(charset))
	if charset != "" && charset != "utf-8" && charset != "us-ascii" {
		if enc, err := htmlindex.Get(charset); err == nil {
			if out, err := enc.NewDecoder().Bytes(b); err == nil {
				return string(out)
			}
		}
	}
	return strings.ToValidUTF8(string(b), "�")
}

func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(strings.ToLower(charset))
	if err != nil {
		return nil, fmt.Errorf("inbound: unknown charset %s", charset)
	}
	return enc.NewDecoder().Reader(input), nil
}

func decodeHeader(s string) string {
	s = strings.TrimSpace(s)
	if out, err := words.DecodeHeader(s); err == nil {
		s = out
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	return s
}

func addressList(h mail.Header, name string) []string {
	raw := h.Get(name)
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	if list, err := (&mail.AddressParser{WordDecoder: words}).ParseList(raw); err == nil {
		out := make([]string, len(list))
		for i, a := range list {
			if a.Name == "" {
				out[i] = a.Address
			} else {
				out[i] = a.String()
			}
		}
		return out
	}
	out := []string{}
	for _, p := range strings.Split(raw, ",") {
		if p = decodeHeader(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func SafeName(name string) string {
	kept := strings.Trim(strings.Map(safeRune, name), ".")
	return cmp.Or(kept[max(len(kept)-100, 0):], "file")
}

func safeRune(r rune) rune {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
		return r
	case r == ' ':
		return '-'
	}
	return -1
}

func extension(ctype string, known []string) string {
	switch {
	case ctype == "message/rfc822":
		return ".eml"
	case ctype == "text/calendar":
		return ".ics"
	case len(known) > 0:
		return known[0]
	}
	return ".bin"
}
