package inbound

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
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

type sectionKind int

const (
	sectionSkipped sectionKind = iota
	sectionContainer
	sectionLeaf
)

type section struct {
	kind        sectionKind
	boundary    string
	ctype       string
	charset     string
	encoding    string
	disposition string
	filename    string
	contentID   string
}

func sectionOf(h textproto.MIMEHeader, depth, parts int) section {
	if parts > maxParts {
		return section{kind: sectionSkipped}
	}
	ctype, params := contentType(h.Get("Content-Type"))
	disposition, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	if strings.HasPrefix(ctype, "multipart/") && depth < maxDepth {
		return section{kind: containerKind(params["boundary"]), boundary: params["boundary"]}
	}
	return section{
		kind: sectionLeaf, ctype: ctype, charset: params["charset"], disposition: disposition,
		encoding:  h.Get("Content-Transfer-Encoding"),
		filename:  cmp.Or(dparams["filename"], params["name"]),
		contentID: strings.Trim(strings.TrimSpace(h.Get("Content-Id")), "<>"),
	}
}

func contentType(header string) (string, map[string]string) {
	ctype, params, err := mime.ParseMediaType(header)
	if err != nil || ctype == "" {
		return "text/plain", map[string]string{"charset": "us-ascii"}
	}
	return ctype, params
}

func containerKind(boundary string) sectionKind {
	if boundary == "" {
		return sectionSkipped
	}
	return sectionContainer
}

type leaf struct {
	section
	name       string
	content    []byte
	text       string
	extensions []string
}

func (s section) readable() bool {
	return s.disposition != "attachment" && (s.ctype == "text/plain" || s.ctype == "text/html")
}

func placed(m Message, l leaf) Message {
	written := l.readable() && l.name == ""
	switch {
	case written && l.ctype == "text/plain" && m.Text == "":
		m.Text = l.text
		return m
	case written && l.ctype == "text/plain":
		m.Text = m.Text + "\n" + l.text
		return m
	case written && m.HTML == "":
		m.HTML = l.text
		return m
	}
	m.Attachments = slices.Concat(m.Attachments, []Attachment{{
		Filename:    cmp.Or(l.name, attachmentName(l.ctype, l.extensions, len(m.Attachments)+1)),
		ContentType: l.ctype,
		ContentID:   l.contentID,
		Inline:      l.disposition == "inline",
		Content:     l.content,
	}})
	return m
}

func attachmentName(ctype string, extensions []string, n int) string {
	return fmt.Sprintf("attachment-%d%s", n, extension(ctype, extensions))
}

func foreignCharset(named string) string {
	charset := strings.ToLower(strings.TrimSpace(named))
	if charset == "utf-8" || charset == "us-ascii" {
		return ""
	}
	return charset
}

func present(names []string) []string {
	return append([]string{}, over.Keep(names, func(n string) bool { return n != "" })...)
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

type sections struct {
	parts  int
	leaves []leaf
}

type container struct {
	sections
	ended bool
}

func (c container) more() bool { return !c.ended && c.parts <= maxParts }
