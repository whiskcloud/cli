//purity:shell

package stub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/mailattach"
	"github.com/whisk-run/contract/run/runhttp"
	"github.com/whisk-run/contract/sigv4"
)

func (a *api) sendEmail(w http.ResponseWriter, r *http.Request) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The email endpoint needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	var req sendRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, mailattach.MaxRequestBytes))
	if err := dec.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, r, 413, tooLargeBody())
			return
		}
		writeError(w, r, 400, werrors.New("INVALID_REQUEST", "The request body is not JSON.", "Send {to, subject, html, text, from, reply_to, attachments}.", nil))
		return
	}
	to, why := checkMessage(req)
	invalid := messageProblem(why)
	if invalid != nil {
		writeError(w, r, 400, *invalid)
		return
	}
	planned, planProblem := mailattach.Plan(req.Attachments, req.HTML, a.stub.env("WHISK_STORAGE_PREFIX"))
	files, problem := a.stub.readPlanned(r.Context(), planned, planProblem)
	if problem != nil {
		status, body := attachmentProblem(*problem)
		writeError(w, r, status, body)
		return
	}
	m := sentMailOf(req, to, files, newULID(), time.Now().UTC())
	a.stub.store.putMail(&m)
	a.stub.logf("%s", sentMailLine(m, files))
	writeJSON(w, 202, map[string]any{"id": m.ID, "recipients": len(to), "sent_at": m.SentAt})
}

func (s *stub) readPlanned(ctx context.Context, files []mailattach.File, problem *mailattach.Problem) ([]mailattach.File, *mailattach.Problem) {
	if problem != nil {
		return files, problem
	}
	return s.readFiles(ctx, files)
}

const fileTimeout = 30 * time.Second

func (s *stub) readFiles(ctx context.Context, files []mailattach.File) ([]mailattach.File, *mailattach.Problem) {
	return s.readFrom(ctx, files, 0)
}

func (s *stub) readFrom(ctx context.Context, held []mailattach.File, from int) ([]mailattach.File, *mailattach.Problem) {
	at, left := nextStored(held, from)
	if !left {
		problem := mailattach.Check(held)
		return filesUnless(held, problem), problem
	}
	f := held[at]
	content, size, err := s.getObject(ctx, f.StorageKey, mailattach.Budget(held))
	problem := readProblem(err, at, f, held, size)
	if problem != nil {
		return nil, problem
	}
	return s.readFrom(ctx, withFileContent(held, at, content), at+1)
}

func (s *stub) getObject(ctx context.Context, key string, room int64) ([]byte, int64, error) {
	address, err := objectAddress(s.env("WHISK_STORAGE_ENDPOINT"), s.env("WHISK_STORAGE_BUCKET"), key)
	if err != nil {
		return nil, 0, err
	}
	timed, cancel := context.WithTimeout(ctx, fileTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(timed, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	signV4(req, s.env("WHISK_STORAGE_ACCESS_KEY"), s.env("WHISK_STORAGE_SECRET_KEY"), orDefault(s.env("WHISK_STORAGE_REGION"), "us-east-1"), time.Now().UTC())
	res, err := runhttp.Client(fileTimeout).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	length, refused := objectVerdict(res.StatusCode, res.Status, res.ContentLength, room)
	if refused != nil {
		return nil, length, refused
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, room+1))
	if err != nil {
		return nil, 0, err
	}
	size, over := bodyVerdict(len(body), room)
	return objectBody(body, over), size, over
}

func (a *api) emailSend(w http.ResponseWriter, r *http.Request, id string) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The email endpoint needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	m, found := a.stub.store.mail(id)
	answer, missing := emailSendAnswer(m, found, id)
	if missing != nil {
		writeError(w, r, 404, *missing)
		return
	}
	writeJSON(w, 200, answer)
}

func signV4(req *http.Request, accessKey, secretKey, region string, now time.Time) {
	amz := sigv4.Stamp(now)
	req.Header.Set("X-Amz-Date", amz)
	req.Header.Set("X-Amz-Content-Sha256", sigv4.Unsigned)
	req.Header.Set("Authorization", sigv4.Authorization(accessKey, secretKey, sigv4.ScopeAt(amz, region, "s3"), amz, sigv4.Request{
		Method: req.Method, Path: req.URL.EscapedPath(), Payload: sigv4.Unsigned,
		Headers: map[string]string{"host": req.URL.Host, "x-amz-content-sha256": sigv4.Unsigned, "x-amz-date": amz},
	}))
}

func checkMessage(req sendRequest) ([]string, string) {
	to, why := messageShape(req)
	misshapen := why != ""
	if misshapen {
		return nil, why
	}
	for _, addr := range namedAddresses(req, to) {
		_, err := mail.ParseAddress(addr)
		refused := unaddressable(addr, err)
		if refused {
			return nil, addressRefusal(addr)
		}
	}
	return to, ""
}
