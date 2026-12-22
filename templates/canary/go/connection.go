package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"iter"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var connectionName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)

var envName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

var connectionMethods = map[string]bool{"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

func connectionTarget(lookup func(string) string, name, path string) (string, error) {
	if !connectionName.MatchString(name) {
		return "", errors.New("name is a connection name, such as erp")
	}
	if !strings.HasPrefix(path, "/") {
		return "", errors.New("path starts with /")
	}
	base := lookup("WHISK_CONNECTION_" + strings.ToUpper(name) + "_URL")
	if base == "" {
		return "", errors.New("WHISK_CONNECTION_" + strings.ToUpper(name) + "_URL is not set: whisk.yaml declares no connection " + name)
	}
	return strings.TrimSuffix(base, "/") + path, nil
}

func envPresence(names string, lookup func(string) (string, bool)) (map[string]bool, error) {
	wanted := slices.Collect(listedNames(names))
	switch {
	case slices.ContainsFunc(wanted, func(n string) bool { return !envName.MatchString(n) }):
		return nil, errors.New("names are upper-case variable names separated by commas")
	case len(wanted) == 0:
		return nil, errors.New("names is required: the variables to look for, separated by commas")
	}
	return maps.Collect(func(yield func(string, bool) bool) {
		for _, n := range wanted {
			_, set := lookup(n)
			if !yield(n, set) {
				return
			}
		}
	}), nil
}

func listedNames(names string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, n := range strings.Split(names, ",") {
			trimmed := strings.TrimSpace(n)
			if trimmed != "" && !yield(trimmed) {
				return
			}
		}
	}
}

var noRedirects = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

const brokerAddress = "http://connect.internal.whisk:8443/"

type connectionAsk struct {
	method  string
	target  string
	body    []byte
	headers http.Header
}

type askBases struct {
	declared, proposals, secrets string
}

func askConnection(q url.Values, bases askBases, token string) (connectionAsk, error) {
	if q.Get("asked") != "" {
		return askSecret(q, bases.secrets, token)
	}
	if q.Get("proposed") != "" {
		return askProposed(q, bases.proposals, token)
	}
	declared := bases.declared
	method := cmp.Or(strings.ToUpper(q.Get("method")), http.MethodGet)
	if !connectionMethods[method] {
		return connectionAsk{}, errors.New("method is one of GET, HEAD, POST, PUT, PATCH, DELETE")
	}
	base := connectionBase(q.Get("base"), q.Get("name"), declared)
	target, err := connectionTarget(func(string) string { return base }, q.Get("name"), q.Get("path"))
	return connectionAsk{method: method, target: target, body: []byte(q.Get("body")), headers: connectionHeaders(q.Get("body") != "", q.Get("token") != "none", token)}, err
}

func connectionBase(asked, name, declared string) string {
	switch {
	case asked == "":
		return declared
	case asked == brokerAddress+name:
		return asked
	}
	return ""
}

func connectionHeaders(body, withToken bool, token string) http.Header {
	return http.Header{
		"Accept":              {"application/json"},
		"Content-Type":        headerIf(body, "application/json"),
		"Whisk-Service-Token": headerIf(withToken, token),
	}
}

func headerIf(present bool, value string) []string {
	if present {
		return []string{value}
	}
	return nil
}

func askProposed(q url.Values, base, token string) (connectionAsk, error) {
	method := strings.ToUpper(q.Get("proposed"))
	target, err := proposedTarget(base, method, q.Get("name"))
	return connectionAsk{method: method, target: target, body: []byte(q.Get("body")),
		headers: http.Header{"Accept": {"application/json"}, "Content-Type": {"application/json"}, "Authorization": {"Bearer " + token}}}, err
}

var secretName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

func askSecret(q url.Values, base, token string) (connectionAsk, error) {
	method := strings.ToUpper(q.Get("asked"))
	target, err := askedTarget(base, method, q.Get("name"))
	return connectionAsk{method: method, target: target, body: []byte(q.Get("body")),
		headers: http.Header{"Accept": {"application/json"}, "Content-Type": {"application/json"}, "Authorization": {"Bearer " + token}}}, err
}

func askedTarget(base, method, name string) (string, error) {
	switch {
	case base == "":
		return "", errors.New("WHISK_PROPOSED_SECRETS_URL is not set")
	case method == http.MethodGet && name == "":
		return base, nil
	case method != http.MethodGet && method != http.MethodPut && method != http.MethodDelete:
		return "", errors.New("asked is GET, PUT or DELETE")
	case !secretName.MatchString(name):
		return "", errors.New("name is a secret name, such as SALES_DATABASE_URL")
	}
	return base + "/" + name, nil
}

func proposedTarget(base, method, name string) (string, error) {
	switch {
	case base == "":
		return "", errors.New("WHISK_PROPOSED_CONNECTIONS_URL is not set")
	case method == http.MethodGet && name == "":
		return base, nil
	case method != http.MethodGet && method != http.MethodPut && method != http.MethodDelete:
		return "", errors.New("proposed is GET, PUT or DELETE")
	case !connectionName.MatchString(name):
		return "", errors.New("name is a connection name, such as stripe")
	}
	return base + "/" + name, nil
}

func connectionRequest(ctx context.Context, ask connectionAsk, u *url.URL) *http.Request {
	r := &http.Request{Method: ask.method, URL: u, Host: u.Host, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: ask.headers,
		Body: io.NopCloser(bytes.NewReader(ask.body)), ContentLength: int64(len(ask.body))}
	return r.WithContext(ctx)
}

func connectionAnswer(status int, header http.Header, answer []byte) map[string]any {
	return map[string]any{"status": status, "broker": header.Get("Whisk-Broker"), "location": header.Get("Location"), "code": errorCode(answer), "body": string(answer)}
}
