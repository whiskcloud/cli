//purity:shell

package inbound

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
	"golang.org/x/text/encoding/htmlindex"
)

func unquoted(body []byte) []byte {
	out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(body)))
	if err != nil {
		return body
	}
	return out
}

func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(strings.ToLower(charset))
	if err != nil {
		return nil, fmt.Errorf("inbound: unknown charset %s", charset)
	}
	return enc.NewDecoder().Reader(input), nil
}

var words = &mime.WordDecoder{CharsetReader: charsetReader}

func Parse(raw []byte) (Message, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, ErrUnreadable
	}
	h := msg.Header
	date, _ := h.Date()
	body, _ := io.ReadAll(msg.Body)
	read := readSection(sections{}, textproto.MIMEHeader(h), body, 0)
	return over.Fold(read.leaves, Message{
		MessageID:  strings.TrimSpace(h.Get("Message-Id")),
		From:       decodeHeader(h.Get("From")),
		To:         addressList(h.Get("To")),
		Cc:         addressList(h.Get("Cc")),
		ReplyTo:    decodeHeader(h.Get("Reply-To")),
		Subject:    decodeHeader(h.Get("Subject")),
		Date:       date,
		InReplyTo:  strings.TrimSpace(h.Get("In-Reply-To")),
		References: strings.Fields(h.Get("References")),
	}, placed), nil
}

func readSection(read sections, h textproto.MIMEHeader, body []byte, depth int) sections {
	read.parts++
	found := sectionOf(h, depth, read.parts)
	switch found.kind {
	case sectionContainer:
		return readContainer(read, found.boundary, body, depth)
	case sectionLeaf:
		read.leaves = slices.Concat(read.leaves, []leaf{readLeaf(found, body)})
		return read
	default:
		return read
	}
}

func readContainer(read sections, boundary string, body []byte, depth int) sections {
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	return over.While(container{sections: read}, container.more, func(c container) container {
		h, content, err := nextPart(mr)
		if err != nil {
			return container{sections: c.sections, ended: true}
		}
		return container{sections: readSection(c.sections, h, content, depth+1)}
	}).sections
}

func readLeaf(s section, body []byte) leaf {
	known, _ := mime.ExtensionsByType(s.ctype)
	content := decodeTransfer(s.encoding, body)
	return leaf{section: s, name: decodeHeader(s.filename), content: content, text: textOf(s, content), extensions: known}
}

func textOf(s section, content []byte) string {
	if !s.readable() {
		return ""
	}
	return toUTF8(content, s.charset)
}

func toUTF8(b []byte, charset string) string {
	enc, err := htmlindex.Get(foreignCharset(charset))
	if err != nil {
		return strings.ToValidUTF8(string(b), "�")
	}
	out, err := enc.NewDecoder().Bytes(b)
	if err != nil {
		return strings.ToValidUTF8(string(b), "�")
	}
	return string(out)
}

func decodeHeader(s string) string {
	trimmed := strings.TrimSpace(s)
	out, err := words.DecodeHeader(trimmed)
	if err != nil {
		return strings.ToValidUTF8(trimmed, "�")
	}
	return strings.ToValidUTF8(out, "�")
}

func addressList(raw string) []string {
	list, err := (&mail.AddressParser{WordDecoder: words}).ParseList(raw)
	if err != nil {
		return present(over.Map(strings.Split(raw, ","), decodeHeader))
	}
	return over.Map(list, shownAddress)
}

func shownAddress(a *mail.Address) string {
	if a.Name == "" {
		return a.Address
	}
	return a.String()
}

func nextPart(mr *multipart.Reader) (textproto.MIMEHeader, []byte, error) {
	p, err := mr.NextRawPart()
	if err != nil {
		return nil, nil, err
	}
	content, err := io.ReadAll(p)
	return p.Header, content, err
}
