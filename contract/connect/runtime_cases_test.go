package connect

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type caseEnv struct {
	Secrets map[string]string `json:"secrets"`
	Request struct {
		Method string `json:"method"`
		URL    string `json:"url"`
		Host   string `json:"host"`
		Path   string `json:"path"`
		Query  string `json:"query"`
		Body   string `json:"body"`
	} `json:"request"`
	Token string `json:"token"`
	NowMS int64  `json:"now_ms"`
	Nonce string `json:"nonce"`
	UUID  string `json:"uuid"`
}

type templateCase struct {
	Src   string `json:"src"`
	Ctx   string `json:"ctx"`
	Out   string `json:"out,omitempty"`
	Error string `json:"error,omitempty"`
}

type placeCase struct {
	Body  map[string]string `json:"body"`
	In    string            `json:"in"`
	Out   string            `json:"out,omitempty"`
	Error string            `json:"error,omitempty"`
}

type matchCase struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   string `json:"body"`
	Op     string `json:"op"`
}

type scanCase struct {
	Pointers []string          `json:"pointers"`
	Body     string            `json:"body"`
	Found    map[string]string `json:"found,omitempty"`
	Error    string            `json:"error,omitempty"`
}

type tokenCase struct {
	Step  TokenStep `json:"step"`
	Body  string    `json:"body"`
	Token string    `json:"token,omitempty"`
	Life  int       `json:"life,omitempty"`
	Error string    `json:"error,omitempty"`
}

type upstreamCase struct {
	Base   string      `json:"base"`
	Path   string      `json:"path"`
	Query  string      `json:"query"`
	Placed [][2]string `json:"placed"`
	URL    string      `json:"url"`
}

type renderTokenCase struct {
	Step    TokenStep         `json:"step"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

type meterCase struct {
	ContentType string             `json:"content_type"`
	Chunks      []string           `json:"chunks"`
	Values      map[string]float64 `json:"values"`
	Micros      int64              `json:"micros"`
	Found       bool               `json:"found"`
}

type runtimeCases struct {
	Env         caseEnv           `json:"env"`
	Templates   []templateCase    `json:"templates"`
	Place       []placeCase       `json:"place"`
	Match       []matchCase       `json:"match"`
	Operations  []Operation       `json:"operations"`
	Scan        []scanCase        `json:"scan"`
	Tokens      []tokenCase       `json:"tokens"`
	Upstream    []upstreamCase    `json:"upstream"`
	RenderToken []renderTokenCase `json:"render_token"`
	Meter       []meterCase       `json:"meter"`
	AI          AI                `json:"ai"`
}

const runtimeCasesFile = "testdata/runtime.json"

func (c caseEnv) env(withRequest bool) Env {
	e := Env{Secrets: c.Secrets, Token: c.Token, Now: time.UnixMilli(c.NowMS).UTC(), Nonce: c.Nonce, UUID: c.UUID}
	if withRequest {
		r := c.Request
		e.Request = &Request{Method: r.Method, URL: r.URL, Host: r.Host, Path: r.Path, Query: r.Query, Body: []byte(r.Body)}
	}
	return e
}

func contextNamed(name string) Context {
	switch name {
	case "call":
		return Context{Request: true, Token: true}
	case "token":
		return Context{Token: true}
	}
	return Context{}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (rc *runtimeCases) fill() {
	for i, c := range rc.Templates {
		out, err := render(c.Src, contextNamed(c.Ctx), rc.Env.env(c.Ctx == "call"))
		rc.Templates[i].Out, rc.Templates[i].Error = out, errText(err)
	}
	for i, c := range rc.Place {
		out, err := PlaceBody(Connection{Auth: Auth{Body: c.Body}}, rc.Env.env(true), []byte(c.In))
		rc.Place[i].Out, rc.Place[i].Error = string(out), errText(err)
	}
	conn := Connection{Operations: rc.Operations}.WithDefaults()
	for i, c := range rc.Match {
		doc, _ := DecodeBody([]byte(c.Body))
		op, ok := Match(conn.Operations, c.Method, c.Path, doc)
		rc.Match[i].Op = map[bool]string{true: op.Name}[ok]
	}
	for i, c := range rc.Scan {
		found, err := ScanBody(strings.NewReader(c.Body), c.Pointers)
		rc.Scan[i].Found, rc.Scan[i].Error = found, errText(err)
	}
	for i, c := range rc.Tokens {
		tok, life, err := ReadToken(c.Step, []byte(c.Body))
		rc.Tokens[i].Token, rc.Tokens[i].Life, rc.Tokens[i].Error = tok, life, errText(err)
	}
	for i, c := range rc.Upstream {
		u, err := Upstream(c.Base, c.Path, c.Query)
		if err != nil {
			rc.Upstream[i].URL = ""
			continue
		}
		if len(c.Placed) > 0 {
			q := u.Query()
			for _, kv := range c.Placed {
				q.Set(kv[0], kv[1])
			}
			u.RawQuery = q.Encode()
		}
		rc.Upstream[i].URL = u.String()
	}
	for i, c := range rc.RenderToken {
		step := *Connection{Auth: Auth{Token: &c.Step}}.WithDefaults().Auth.Token
		tr, err := RenderToken(step, rc.Env.env(false))
		if err != nil {
			continue
		}
		headers := map[string]string{}
		for k := range tr.Headers {
			headers[k] = tr.Headers.Get(k)
		}
		rc.RenderToken[i].Method, rc.RenderToken[i].URL, rc.RenderToken[i].Headers, rc.RenderToken[i].Body = tr.Method, tr.URL, headers, string(tr.Body)
	}
	for i, c := range rc.Meter {
		m := NewMeter(rc.AI, c.ContentType)
		for _, chunk := range c.Chunks {
			_, _ = m.Write([]byte(chunk))
		}
		values := m.Close()
		out := map[string]float64{}
		for k, v := range values {
			out[strconv.Itoa(k)] = v
		}
		micros, found := rc.AI.Price(values)
		rc.Meter[i].Values, rc.Meter[i].Micros, rc.Meter[i].Found = out, micros, found
	}
}

func TestRuntimeAnswersTheSharedCases(t *testing.T) {
	raw, err := os.ReadFile(runtimeCasesFile)
	if err != nil {
		t.Fatal(err)
	}
	var rc runtimeCases
	if err := json.Unmarshal(raw, &rc); err != nil {
		t.Fatal(err)
	}
	rc.fill()
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rc); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(runtimeCasesFile, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bytes.Equal(out.Bytes(), raw) {
		t.Fatal(errors.New(runtimeCasesFile + " no longer matches what this package answers; read the difference with UPDATE_GOLDEN=1 go test -run TestRuntimeAnswersTheSharedCases and git diff, and change flow/crates/connect to match"))
	}
}
