package whisk

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

const callAnswerLimit = 10 << 20

const agentCredentialPrefix = "whsk_agent_"

var callMethods = map[string]bool{"GET": true, "HEAD": true, "OPTIONS": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

func invalidPath(path, why string) error {
	return output.New("INVALID_REQUEST", why, "Pass a path on the app that starts with /, such as /cms/api/pages?limit=5.", map[string]any{"path": path})
}

func targetOf(base, path string, b *url.URL, baseErr error, p *url.URL, pathErr error) (*url.URL, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
		return nil, invalidPath(path, fmt.Sprintf("%q is not a path on the app: whisk call reaches only the app's own address.", path))
	}
	if baseErr != nil || b.Host == "" || (b.Scheme != "https" && b.Scheme != "http") {
		return nil, output.New("PLATFORM_UNAVAILABLE", fmt.Sprintf("The platform gave the app no usable address (%q).", base), "Retry; run whisk status to see the app's address.", map[string]any{"url": base})
	}
	if pathErr != nil {
		return nil, invalidPath(path, fmt.Sprintf("%q is not a path the CLI can send: %s.", path, pathErr.Error()))
	}
	origin := &url.URL{Scheme: b.Scheme, Host: b.Host}
	u := origin.ResolveReference(p)
	if u.Scheme != b.Scheme || u.Host != b.Host {
		return nil, invalidPath(path, fmt.Sprintf("%q leaves the app's address.", path))
	}
	prefix := strings.TrimRight(b.Path, "/")
	if prefix == "" {
		return u, nil
	}
	return underPrefix(prefix, b, u), nil
}

func underPrefix(prefix string, b, u *url.URL) *url.URL {
	joined := prefix + u.Path
	return &url.URL{Scheme: u.Scheme, Opaque: u.Opaque, User: u.User, Host: u.Host, Path: joined, RawPath: rawUnder(b, u), OmitHost: u.OmitHost,
		ForceQuery: u.ForceQuery, RawQuery: u.RawQuery, Fragment: u.Fragment, RawFragment: u.RawFragment}
}

func rawUnder(b, u *url.URL) string {
	return strings.TrimRight(b.EscapedPath(), "/") + u.EscapedPath()
}

type headerLine struct {
	name, value string
	err         error
}

func headerLineOf(line string) headerLine {
	before, value, ok := strings.Cut(line, ":")
	name := strings.TrimSpace(before)
	if !ok || name == "" || strings.ContainsAny(name, " \t") {
		return headerLine{err: output.New("INVALID_REQUEST", fmt.Sprintf("%q is not a header.", line), `Pass each header as --header "Name: value".`, map[string]any{"header": line})}
	}
	switch strings.ToLower(name) {
	case "authorization", "cookie", "host":
		return headerLine{err: output.New("INVALID_REQUEST", "whisk call sets "+name+" itself.", "Drop the --header for "+name+"; the CLI sends your Whisk credential.", map[string]any{"header": name})}
	}
	return headerLine{name: http.CanonicalHeaderKey(name), value: strings.TrimSpace(value)}
}

func callHeaders(raw []string) (http.Header, error) {
	lines := lo.Map(raw, func(line string, _ int) headerLine { return headerLineOf(line) })
	if bad, failed := lo.Find(lines, func(l headerLine) bool { return l.err != nil }); failed {
		return nil, bad.err
	}
	return http.Header(lo.SliceToMap(lines, func(l headerLine) (string, []string) {
		return l.name, lo.FilterMap(lines, func(o headerLine, _ int) (string, bool) { return o.value, o.name == l.name })
	})), nil
}

func isJSONType(ct string) bool {
	media := strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	return media == "application/json" || strings.HasSuffix(media, "+json")
}

type callAnswer struct {
	Status      int
	ContentType string
	RequestID   string
	Location    string
	Body        []byte
	Truncated   bool
}

func (a callAnswer) bodyValue() any {
	if len(a.Body) == 0 {
		return nil
	}
	if isJSONType(a.ContentType) && !a.Truncated && json.Valid(a.Body) {
		return json.RawMessage(a.Body)
	}
	return string(a.Body)
}

func platformRefusal(a callAnswer) *output.Error {
	if a.Status < 400 || !isJSONType(a.ContentType) {
		return nil
	}
	var b werrors.Body
	if json.Unmarshal(a.Body, &b) != nil || b.Error.Code == "" {
		return nil
	}
	if _, known := werrors.Lookup(b.Error.Code); !known || b.Error.Docs != werrors.DocsBase+b.Error.Code {
		return nil
	}
	return &output.Error{Code: b.Error.Code, Message: b.Error.Message, Fix: b.Error.Fix, Docs: b.Error.Docs, Details: b.Error.Details, Status: a.Status}
}

func callOutcome(method string, u *url.URL, a callAnswer) error {
	if a.Status >= 200 && a.Status < 300 {
		return nil
	}
	if e := platformRefusal(a); e != nil {
		return e
	}
	details := lo.Assign(
		map[string]any{"status": a.Status, "method": method, "url": u.String(), "body": a.bodyValue()},
		filled("request_id", a.RequestID),
		filled("location", a.Location),
	)
	return &output.Error{Code: "CALL_FAILED", Message: fmt.Sprintf("The app answered %s %s with %d %s.", method, u.Path, a.Status, http.StatusText(a.Status)),
		Fix: callFix(a.Status), Docs: werrors.DocsBase + "CALL_FAILED", Details: details, Status: a.Status}
}

func filled(key, value string) map[string]any {
	if value == "" {
		return nil
	}
	return map[string]any{key: value}
}

func callFix(status int) string {
	if status >= 300 && status < 400 {
		return "The app answered with a redirect, which whisk call does not follow. Send the request to the path in details.location if it is the app's own."
	}
	return "Read the app's answer in details.body, correct the request and send it again. whisk logs --since 10m shows the app's side of it."
}

func bodyReadError(data string, err error) *output.Error {
	return output.New("INVALID_REQUEST", "The body could not be read: "+err.Error(), "Check the path after @, relative to the working directory.", map[string]any{"data": data})
}

func callBodyPlan(data string, raw []byte, header http.Header) ([]byte, http.Header, error) {
	if data == "" {
		return nil, header, nil
	}
	h := lo.Ternary(header.Get("Content-Type") == "", http.Header(lo.Assign(header, map[string][]string{"Content-Type": {"application/json"}})), header)
	if isJSONType(h.Get("Content-Type")) && !json.Valid(raw) {
		return nil, header, output.New("INVALID_REQUEST", "The body is not valid JSON.", "Fix the JSON, or set another type with --header \"Content-Type: ...\".", map[string]any{"data": data})
	}
	return raw, h, nil
}

func signedHeader(header http.Header, token, signature string) http.Header {
	accept := lo.Ternary(header.Get("Accept") == "", map[string][]string{"Accept": {"application/json"}}, nil)
	signed := lo.Ternary(signature == "", nil, map[string][]string{http.CanonicalHeaderKey(tokensig.Header): {signature}})
	return http.Header(lo.Assign(map[string][]string(header.Clone()), accept, signed,
		map[string][]string{"Authorization": {"Bearer " + token}, "User-Agent": {"whisk-cli/" + Version}}))
}

func unmadeCall(err error) error {
	return output.New("INVALID_REQUEST", "The request could not be made: "+err.Error(), "Check the path.", nil)
}

func unansweredCall(method string, u *url.URL, timeout time.Duration, late bool, err error) error {
	if late {
		return output.New("PLATFORM_UNAVAILABLE", fmt.Sprintf("%s %s had no answer within %s.", method, u.Path, timeout),
			"Check whether it was made before sending it again (a GET of the same record); raise --timeout for a slow route, or read whisk logs --since 10m.", map[string]any{"url": u.String(), "timeout": timeout.String()})
	}
	return output.New("PLATFORM_UNAVAILABLE", "The app's address could not be reached: "+err.Error(), "Retry with backoff; run whisk status to see the app.", map[string]any{"url": u.String()})
}

func cutOffAnswer(u *url.URL, status int, err error) error {
	return output.New("PLATFORM_UNAVAILABLE", "The app's answer was cut off: "+err.Error(), "Send the request again; check first whether a change was made.", map[string]any{"url": u.String(), "status": status})
}

func answerOf(status int, header http.Header, raw []byte) callAnswer {
	kept := raw[:min(len(raw), callAnswerLimit)]
	return callAnswer{Status: status, ContentType: header.Get("Content-Type"), RequestID: header.Get("X-Whisk-Request-Id"), Location: header.Get("Location"), Body: kept, Truncated: len(raw) > callAnswerLimit}
}

func callBodyText(a callAnswer, indented string, indentErr error) string {
	if len(a.Body) == 0 {
		return ""
	}
	cut := lo.Ternary(a.Truncated, fmt.Sprintf("(answer cut at %d MB)\n", callAnswerLimit>>20), "")
	if isJSONType(a.ContentType) && indentErr == nil {
		return indented + "\n" + cut
	}
	end := lo.Ternary(bytes.HasSuffix(a.Body, []byte("\n")), "", "\n")
	return string(a.Body) + end + cut
}

func underDir(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func unsavedAnswer(path string, err error) error {
	return output.New("CLI_ERROR", "The answer could not be saved: "+err.Error(), "Check the folder in --output exists and can be written.", map[string]any{"output": path})
}

func truncatedSave(path string, a callAnswer) *output.Error {
	if !a.Truncated {
		return nil
	}
	return output.New("CLI_ERROR", fmt.Sprintf("The answer was over %d MB; %s holds only its first %d MB.", callAnswerLimit>>20, path, callAnswerLimit>>20),
		"Ask the app for less at a time, such as a page of the list.", map[string]any{"output": path, "bytes": len(a.Body)})
}

type callSite struct {
	org, app, envName, method, url string
}

func (c callSite) result(a callAnswer, rest map[string]any) map[string]any {
	return lo.Assign(
		map[string]any{"org": c.org, "app": c.app, "environment": c.envName, "method": c.method, "url": c.url, "status": a.Status, "content_type": a.ContentType},
		rest,
		filled("request_id", a.RequestID),
	)
}

func (c callSite) line(a callAnswer) string {
	return fmt.Sprintf("%d %s from %s %s\n", a.Status, http.StatusText(a.Status), c.method, c.url)
}

func bodyIsData(_ *pflag.FlagSet, name string) pflag.NormalizedName {
	return pflag.NormalizedName(lo.Ternary(name == "body", "data", name))
}

func callCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Aliases: []string{"request"},
		Use:     "call <METHOD> <path> [--data '<json>' | --data @file.json | --data -] [--header 'Name: value'] [--env name] | call --batch <file.ndjson | -> [--parallel n]",
		Short:   "Send a request to the app's own API as the person you act for",
		Long: `Sends one request to the app's own address with your Whisk credential, so you use the app's
API exactly as the person you act for may: read and change its pages, records and settings
through the app, never its database. The edge lets you in with that person's grants, removes
the credential and tells the app which agent sent it, and the app records the change as theirs.

The credential goes only to the app's address and is never printed. It is your whisk login,
signed on this computer, when the person is an owner of the app's business; otherwise an
agent's credential (WHISK_TOKEN from an agent identity, or from whisk agent-token create). An
agent identity needs read for GET and change for anything else. --data sends a body: JSON text,
@file to read a file, or - for stdin; JSON goes as application/json unless --header sets a
Content-Type. Redirects are not followed. The app's address is remembered on this computer for
an hour, so each call is one request to the app.

--batch sends many requests in one run over one connection, much faster than one whisk call
each: a file (or - for stdin) with one JSON request per line, {"method", "path", "data",
"headers"}, where data is the JSON body. It prints one JSON line per request, in the order
given: {line, method, path, status, body, request_id}, or {line, method, path, error} for one
that failed, then the summary. --parallel sends up to 8 at once; leave it at 1 when a later
request needs an earlier one made first.

Prints the app's answer. --json prints {status, url, body, request_id}, with body as JSON when
the app answered JSON. An answer outside 2xx is CALL_FAILED with the answer in details; the
edge's own refusals keep their code (AGENT_CATEGORY, TOKEN_SCOPE, TOKEN_SIGNATURE, FORBIDDEN_ROLE).`,
		Example: `  whisk call GET /cms/api/product-pages?limit=5
  whisk call PATCH /cms/api/product-pages/4 --data @page.json
  whisk call --batch contacts.ndjson --parallel 4`,
		Args: cobra.RangeArgs(0, 2),
		RunE: run,
	}
}

type callOptions struct {
	Method, Data, Environment, Batch, Output string
	Headers                                  []string
	Timeout                                  time.Duration
	Parallel                                 int
}

func timeoutProblem(timeout time.Duration) *output.Error {
	if timeout > 0 && timeout <= 10*time.Minute {
		return nil
	}
	return output.New("INVALID_REQUEST", "--timeout must be more than 0 and at most 10m.", "Pass a duration such as 60s.", map[string]any{"timeout": timeout.String()})
}

func callArgs(method string, args []string) []string {
	return slices.Concat(lo.Ternary(method == "", nil, []string{method}), args)
}

func validateBatchArgs(args []string, data string, headers []string, parallel int, timeout time.Duration) *output.Error {
	if len(args) != 0 || data != "" || len(headers) != 0 {
		return output.New("INVALID_REQUEST", "--batch takes its requests from its file, not from the command line.", "Put each request's method, path, data and headers on its own line of the file, or drop --batch to send one.", nil)
	}
	if e := timeoutProblem(timeout); e != nil {
		return e
	}
	if parallel < 1 || parallel > callBatchParallelMax {
		return output.New("INVALID_REQUEST", fmt.Sprintf("--parallel must be 1 to %d.", callBatchParallelMax), "Pass --parallel 4, or leave it at 1 when later requests need earlier ones made first.", map[string]any{"parallel": parallel})
	}
	return nil
}

func validateCallArgs(args []string, timeout time.Duration) *output.Error {
	if len(args) != 2 {
		return output.New("INVALID_REQUEST", "whisk call needs a method and a path.", "Pass them as whisk call GET /path, or send many with --batch file.ndjson.", map[string]any{"args": args})
	}
	if !callMethods[strings.ToUpper(args[0])] {
		return output.New("INVALID_REQUEST", fmt.Sprintf("%q is not a method whisk call sends.", args[0]), "Pass GET, POST, PUT, PATCH, DELETE, HEAD or OPTIONS.", map[string]any{"method": args[0]})
	}
	return timeoutProblem(timeout)
}

func pickEnvironment(org, app string, envs []apitypes.Environment, want string) (string, string, error) {
	hit, found := lo.Find(envs, func(e apitypes.Environment) bool { return e.Name == want || e.Name == "preview:"+want })
	if found {
		return hit.URL, hit.Name, nil
	}
	names := lo.Map(envs, func(e apitypes.Environment, _ int) string { return e.Name })
	return "", "", output.New("NOT_FOUND", fmt.Sprintf("%s/%s has no environment %q.", org, app, want), "Pass one of: "+strings.Join(names, ", ")+".", map[string]any{"environment": want, "environments": names})
}

func callCredentialPlan(profile string, cred config.Credential, found, envToken bool) (credentialPlan, error) {
	if !found || cred.Token == "" {
		return credentialPlan{}, output.New("AUTH_REQUIRED", "No token for profile "+profile+".", "Run whisk login, or set WHISK_TOKEN to your agent identity's credential or a token from whisk agent-token create.", map[string]any{"profile": profile})
	}
	if !strings.HasPrefix(cred.Token, agentCredentialPrefix) {
		return credentialPlan{}, output.New("TOKEN_SCOPE", "Only a whisk login or an agent's credential reaches an app as its person; this token is neither.",
			"Run whisk login, or set WHISK_TOKEN to an agent identity's credential, or ask the person to run whisk agent-token create --label \"<agent>\" and set it as WHISK_TOKEN.", nil)
	}
	return credentialPlan{Token: cred.Token, Signed: cred.PrivateKey != "" && !envToken}, nil
}

func keyUnreadable(profile string, err error) error {
	return output.New("AUTH_REQUIRED", "The key stored with profile "+profile+"'s token cannot be read: "+err.Error()+".",
		"Run whisk login again on this computer.", map[string]any{"profile": profile})
}

func needsRefresh(cached bool, a callAnswer, unreached bool, sendErr error) bool {
	return cached && callAddressStale(a, unreached, sendErr)
}

func refreshLookup(cached, alreadyRefreshed bool) bool {
	return cached && !alreadyRefreshed
}

func addressChanged(was, fresh string) bool {
	return fresh != "" && fresh != was
}

func batchSummary(items []callBatchItem, results []map[string]any) ([]int, *output.Error) {
	failed := lo.FilterMap(items, func(it callBatchItem, i int) (int, bool) {
		_, bad := results[i]["error"]
		return it.Line, bad
	})
	if len(failed) == 0 {
		return failed, nil
	}
	return failed, &output.Error{Code: "CALL_FAILED", Message: fmt.Sprintf("%d of %d requests in the batch failed.", len(failed), len(items)),
		Fix:     "Read each failed line's error above, correct those requests and send only them again; the others were made.",
		Details: map[string]any{"requests": len(items), "failed": len(failed), "lines": failed[:min(len(failed), 50)]}}
}

func batchStatusLine(requests int, org, app string, took time.Duration, failed int) string {
	return fmt.Sprintf("%d requests to %s/%s in %s: %d answered 2xx, %d failed", requests, org, app, took, requests-failed, failed)
}

func callVerb(raw string) string { return strings.ToUpper(raw) }

func productionEnv(env string) bool { return env == "" || env == "production" }

func sentOutcome(method string, u *url.URL, a callAnswer, err error) error {
	if err != nil {
		return err
	}
	return callOutcome(method, u, a)
}

type credentialPlan struct {
	Token  string
	Signed bool
}

func unreached(err error) bool {
	return neverConnected(err) || serverUnverified(err)
}

func neverConnected(err error) bool {
	var dns *net.DNSError
	var op *net.OpError
	return errors.As(err, &dns) || (errors.As(err, &op) && op.Op == "dial")
}

func serverUnverified(err error) bool {
	var host x509.HostnameError
	var unknown x509.UnknownAuthorityError
	var verify *tls.CertificateVerificationError
	return errors.As(err, &host) || errors.As(err, &unknown) || errors.As(err, &verify)
}
