//purity:shell

package connect

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/whisk-run/contract/over"
)

func render(src string, ctx Context, env Env) (string, error) {
	t, _, err := ParseTemplate(src, ctx)
	if err != nil {
		return "", err
	}
	v, failed := t.Eval(env)
	if failed != nil {
		return "", failed
	}
	return oneLine(v)
}

func renderEach(templates map[string]string, ctx Context, env Env) ([]rendered, error) {
	return upToFailure(over.Map(sortedKeys(templates), func(key string) renderAttempt {
		v, err := render(templates[key], ctx, env)
		return renderAttempt{rendered{key, v}, err}
	}))
}

func renderAll(templates map[string]string, ctx Context, env Env) ([]rendered, error) {
	done, err := renderEach(templates, ctx, env)
	if err != nil {
		return nil, err
	}
	return done, nil
}

func PlaceBody(c Connection, env Env, body []byte) ([]byte, error) {
	untouched := leavesBodyAlone(c)
	if untouched {
		return body, nil
	}
	doc, err := DecodeBody(body)
	if err != nil {
		return nil, err
	}
	done, unrendered := renderEach(c.Auth.Body, Context{Token: c.Auth.HasToken()}, env.withoutRequest())
	filled, unplaced := placed(doc, done)
	if unplaced != nil {
		return nil, unplaced
	}
	if unrendered != nil {
		return nil, unrendered
	}
	return EncodeBody(filled)
}

func RenderLogout(c Connection, env Env, token string) (TokenRequest, error) {
	l := *c.Auth.Token.Logout
	headers, err := renderAll(logoutHeaders(l, c.Auth), Context{Token: true}, env.withToken(token))
	if err != nil {
		return TokenRequest{}, err
	}
	return TokenRequest{Method: l.Method, URL: l.URL, Headers: headerOf(headers)}, nil
}

func ReadToken(t TokenStep, body []byte) (string, int, error) {
	var doc any
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", 0, errors.New("the token answer is not JSON")
	}
	tok := tokenIn(doc, t.Field)
	missing := tok == ""
	if missing {
		return "", 0, ErrNoToken
	}
	return tok, keptLifetime(expiresIn(dig(doc, t.ExpiresField), t.Lifetime), t.Lifetime), nil
}

func expiresIn(v any, fallback int) int {
	switch e := v.(type) {
	case float64:
		return int(e)
	case string:
		return scannedLifetime(e, fallback)
	}
	return fallback
}

func scannedLifetime(text string, fallback int) int {
	var n int
	if _, err := fmt.Sscanf(text, "%d", &n); err != nil {
		return fallback
	}
	return n
}

func ReadSignIn(body []byte) (Signed, error) {
	var doc signInAnswer
	if err := json.Unmarshal(body, &doc); err != nil {
		return Signed{}, errors.New("the answer is not JSON")
	}
	return signedFrom(doc, secondsIn(doc.ExpiresIn))
}

func secondsIn(raw json.RawMessage) float64 {
	var n float64
	if err := json.Unmarshal(raw, &n); err != nil {
		return scannedSeconds(raw)
	}
	return n
}

func scannedSeconds(raw json.RawMessage) float64 {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return 0
	}
	var n float64
	_, _ = fmt.Sscanf(text, "%g", &n)
	return n
}
