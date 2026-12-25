package api

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUploadDumpPostsTheForm(t *testing.T) {
	dump := "PGDMP" + strings.Repeat("x", 70000)
	var fields map[string]string
	var file string
	var declared int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		declared = r.ContentLength
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			t.Error(err)
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		fields = map[string]string{}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(p)
			if p.FormName() == "file" {
				file = string(b)
				continue
			}
			if file != "" {
				t.Errorf("field %s comes after the file; a store ignores it", p.FormName())
			}
			fields[p.FormName()] = string(b)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := New(srv.URL, "", "", "test")
	var sent int64
	auth := ImportAuthorisation{URL: srv.URL, Fields: map[string]string{"key": "imports/a/b.pgc", "policy": "p", "Content-Type": "application/octet-stream"}}
	if err := c.UploadDump(context.Background(), auth, strings.NewReader(dump), int64(len(dump)), func(n int64) { sent = n }); err != nil {
		t.Fatal(err)
	}
	if file != dump {
		t.Errorf("the store got %d bytes of file, want %d", len(file), len(dump))
	}
	if fields["key"] != "imports/a/b.pgc" || fields["policy"] != "p" || len(fields) != 3 {
		t.Errorf("fields = %v", fields)
	}
	if declared <= int64(len(dump)) {
		t.Errorf("declared length %d does not cover the dump", declared)
	}
	if sent != int64(len(dump)) {
		t.Errorf("progress ended at %d, want %d", sent, len(dump))
	}
}

func TestUploadDumpRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "<Error><Code>EntityTooLarge</Code></Error>", http.StatusBadRequest)
	}))
	defer srv.Close()
	err := New(srv.URL, "", "", "test").UploadDump(context.Background(), ImportAuthorisation{URL: srv.URL}, strings.NewReader("PGDMP"), 5, nil)
	if err == nil || !strings.Contains(err.Error(), "EntityTooLarge") {
		t.Errorf("err = %v", err)
	}
}

func TestRestoreErrorReadsWrapped(t *testing.T) {
	for _, raw := range []string{
		`{"id":"r1","status":"failed","error":{"error":{"code":"RESTORE_FAILED","message":"m","fix":"f","details":{"step":"loading"}}}}`,
		`{"id":"r1","status":"failed","error":{"code":"RESTORE_FAILED","message":"m","fix":"f","details":{"step":"loading"}}}`,
	} {
		var r Restore
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			t.Fatal(err)
		}
		if e := RestoreError(r); e == nil || e.Code != "RESTORE_FAILED" || e.Fix != "f" || e.Details["step"] != "loading" {
			t.Errorf("%s read as %+v", raw, e)
		}
	}
}

func TestFormPartsHeader(t *testing.T) {
	head, _, _, err := formParts(map[string]string{"key": "k"}, `walk "through".mp4`, "video/mp4")
	if err != nil {
		t.Fatal(err)
	}
	want := `Content-Disposition: form-data; name="file"; filename="walk \"through\".mp4"`
	if !strings.Contains(string(head), want) || !strings.Contains(string(head), "Content-Type: video/mp4") {
		t.Errorf("file part header:\n%s", head)
	}
}

func TestFormLength(t *testing.T) {
	if got := formLength([]byte("head"), 100, []byte("end")); got != 107 {
		t.Errorf("formLength = %d", got)
	}
}
