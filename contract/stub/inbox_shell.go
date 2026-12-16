//purity:shell

package stub

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whisk-run/contract/inbound"
)

func (a *api) receiveMail(w http.ResponseWriter, r *http.Request) {
	s := a.stub
	if s.manifest.Inbox == nil {
		writeError(w, r, 404, inboxNotDeclaredBody())
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, inbound.MaxMessageBytes+1))
	if err != nil {
		writeError(w, r, 400, messageUnreadBody(err))
		return
	}
	msg, err := inbound.Parse(raw)
	if err != nil {
		writeError(w, r, 400, notAMessageBody())
		return
	}
	target := inboxTarget(msg, s.manifest.Name, inbound.Target{Address: s.inboxAddress()})
	now := time.Now().UTC()
	id := newULID()
	reason := inbound.Admit(inbound.Admission{Bytes: int64(len(raw)), From: msg.From, AllowFrom: s.manifest.Inbox.AllowFrom})
	kept := admittedMail(reason)
	files := s.keepAll(inboxFileSpecs(kept, s.appID, id, raw, msg.Attachments))
	delivery := inboxDelivery(msg, target, files, now)
	body, _ := json.Marshal(delivery)
	evt := inboxEvent(id, now, reason, body)
	s.store.putEvent(&evt)
	if !kept {
		s.logf("inbox: dropped %s from %s (%s)", evt.ID, msg.From, reason)
		writeJSON(w, 202, inboxDroppedAnswer(evt.ID, reason))
		return
	}
	s.logf("inbox: %s from %s, %d attachments; delivering to %s", evt.ID, msg.From, len(delivery.Attachments), s.manifest.Inbox.Handler)
	s.hooks.deliverLater(r.Context(), evt.ID)
	writeJSON(w, 202, inboxDeliveredAnswer(evt.ID, target, delivery))
}

func (s *stub) keepAll(specs []fileSpec) []inbound.File {
	files := []inbound.File{}
	for _, spec := range specs {
		files = append(files, s.keep(spec))
	}
	return files
}

func (s *stub) keep(spec fileSpec) inbound.File {
	f := storedFileOf(spec, newULID(), time.Now().UTC())
	s.store.putFile(&f)
	return inbound.File{UploadID: f.ID, Key: f.Key, Bytes: f.Bytes, ContentType: f.ContentType}
}

func (a *api) upload(w http.ResponseWriter, r *http.Request, id string) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("Reading an upload needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	f, found := a.stub.store.file(id)
	if !found {
		writeError(w, r, 404, uploadMissingBody(id))
		return
	}
	writeJSON(w, 200, fileAnswer(*f, a.stub.apiURL))
}

func (a *api) fileContent(w http.ResponseWriter, r *http.Request, id string) {
	f, found := a.stub.store.file(strings.Trim(id, "/"))
	if !found {
		writeError(w, r, 404, fileMissingBody(id))
		return
	}
	w.Header().Set("Content-Type", f.ContentType)
	w.WriteHeader(200)
	_, _ = w.Write(f.content)
}
