package connect

import "net/http"

func RenderToken(t TokenStep, env Env) (TokenRequest, error) {
	quiet := env.withToken("")
	headers, err := renderAll(t.Headers, Context{}, quiet)
	if err != nil {
		return TokenRequest{}, err
	}
	form := tokenFormOf(t)
	values, failed := renderAll(form.templates, Context{}, quiet)
	if failed != nil {
		return TokenRequest{}, failed
	}
	return TokenRequest{Method: t.Method, URL: t.URL, Headers: tokenHeaders(headerOf(headers), form.kind), Body: form.body(values)}, nil
}

func RenderClient(s SignIn, env Env) (Client, error) {
	quiet := env.withToken("")
	id, err := render(s.ClientID, Context{}, quiet)
	if err != nil {
		return Client{}, err
	}
	secret, missing := renderSecret(s.ClientSecret, quiet)
	if missing != nil {
		return Client{}, missing
	}
	return Client{ID: id, Secret: secret}, nil
}

func Apply(c Connection, env Env) (Placed, error) {
	ctx := Context{Request: true, Token: c.Auth.HasToken()}
	headers, err := renderAll(c.Auth.Headers, ctx, env)
	if err != nil {
		return Placed{}, err
	}
	query, missing := renderAll(c.Auth.Query, ctx, env)
	if missing != nil {
		return Placed{}, missing
	}
	return Placed{Headers: headerOf(headers), Query: valuesOf(query)}, nil
}

func RenderRevoke(r RevokeStep, env Env, token string) (TokenRequest, error) {
	carrying := env.withToken(token)
	ctx := Context{Token: true}
	headers, err := renderAll(r.Headers, ctx, carrying)
	if err != nil {
		return TokenRequest{}, err
	}
	values, failed := renderAll(r.Form, ctx, carrying)
	if failed != nil {
		return TokenRequest{}, failed
	}
	return TokenRequest{Method: http.MethodPost, URL: r.URL, Headers: withContentType(headerOf(headers), formType), Body: []byte(valuesOf(values).Encode())}, nil
}
