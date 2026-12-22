//purity:shell

package whisk

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/run/runhttp"
	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/api"
)

func callCmd(s *session) *cobra.Command {
	c := callCommand(func(cmd *cobra.Command, args []string) error { return s.runCall(callOptionsOf(cmd.Flags()), args) })
	c.Flags().String("data", "", "the body: JSON text, @file to read a file, or - for stdin (or --body)")
	c.Flags().StringP("output", "o", "", "save the answer's body to this file instead of printing it")
	c.Flags().SetNormalizeFunc(bodyIsData)
	c.Flags().StringArray("header", nil, `a header to send, "Name: value"; repeatable`)
	c.Flags().String("env", "", "the environment; production when omitted")
	c.Flags().Duration("timeout", 60*time.Second, "how long to wait for each answer, a sleeping app's wake included")
	c.Flags().String("batch", "", "a file of requests, one JSON object per line, or - for stdin")
	c.Flags().Int("parallel", 1, "with --batch, how many requests to send at once, 1 to 8")
	return c
}

func callOptionsOf(flags *pflag.FlagSet) callOptions {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	headers, _ := flags.GetStringArray("header")
	timeout, _ := flags.GetDuration("timeout")
	parallel, _ := flags.GetInt("parallel")
	return callOptions{Data: text("data"), Environment: text("env"), Batch: text("batch"), Output: text("output"), Headers: headers, Timeout: timeout, Parallel: parallel}
}

func (s *session) runCall(o callOptions, args []string) error {
	batching := o.Batch != ""
	if batching {
		return s.runCallBatch(o, args)
	}
	if refused := validateCallArgs(args, o.Timeout); refused != nil {
		return refused
	}
	return s.runCallOne(o, args[0], args[1])
}

func (s *session) runCallBatch(o callOptions, args []string) error {
	if refused := validateBatchArgs(args, o.Data, o.Headers, o.Parallel, o.Timeout); refused != nil {
		return refused
	}
	return s.callBatch(o.Batch, o.Environment, o.Timeout, o.Parallel)
}

func (s *session) runCallOne(o callOptions, rawMethod, path string) error {
	method := callVerb(rawMethod)
	header, err := callHeaders(o.Headers)
	if err != nil {
		return err
	}
	raw, err := callBodyOf(o.Data).read(s)
	if err != nil {
		return err
	}
	body, sent, err := callBodyPlan(o.Data, raw, header)
	if err != nil {
		return err
	}
	token, key, err := s.callCredential()
	if err != nil {
		return err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	addr := s.callResolver(client, org, app, o.Environment)
	hc := callHTTPClient(o.Timeout)
	u, envName, a, err := s.callOnce(addr, hc, method, path, sent, body, token, key, o.Timeout)
	if err != nil {
		return err
	}
	if err := callOutcome(method, u, a); err != nil {
		return err
	}
	return s.callAnswered(o.Output, org, app, envName, method, u.String(), a)
}

func (s *session) callCredential() (string, ed25519.PrivateKey, error) {
	cred, ok, err := s.credential()
	if err != nil {
		return "", nil, err
	}
	token, parse, err := callCredentialPlan(s.profile, cred, ok, s.env.Getenv("WHISK_TOKEN") != "")
	if err != nil {
		return "", nil, err
	}
	if !parse {
		return token, nil, nil
	}
	key, err := tokensig.ParsePrivate(cred.PrivateKey)
	if err != nil {
		return "", nil, keyUnreadable(s.profile, err)
	}
	return token, key, nil
}

func (s *session) appAddress(client *api.Client, org, app, env string) (string, string, error) {
	production := productionEnv(env)
	if production {
		a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
		if err != nil {
			return "", "", wrap(err)
		}
		return a.URL, "production", nil
	}
	envs, err := api.All(s.ctx, client, endpoints.ListEnvironments, org, app)
	if err != nil {
		return "", "", wrap(err)
	}
	return pickEnvironment(org, app, envs, env)
}

type callRequest struct {
	hc      *http.Client
	method  string
	path    string
	header  http.Header
	body    []byte
	token   string
	key     ed25519.PrivateKey
	timeout time.Duration
}

func (s *session) callOnce(res *callAddressResolver, hc *http.Client, method, path string, header http.Header, body []byte, token string, key ed25519.PrivateKey, timeout time.Duration) (*url.URL, string, callAnswer, error) {
	base, envName, cached, err := res.address()
	if err != nil {
		return nil, "", callAnswer{}, err
	}
	u, err := callTarget(base, path)
	if err != nil {
		return nil, "", callAnswer{}, err
	}
	a, gone, err := s.sendCall(hc, method, u, header, body, token, key, timeout)
	retry := needsRefresh(cached, a, gone, err)
	if !retry {
		return u, envName, a, err
	}
	fresh, freshEnv, changed := res.refresh(base)
	if !changed {
		return u, envName, a, err
	}
	return s.callAt(callRequest{hc: hc, method: method, path: path, header: header, body: body, token: token, key: key, timeout: timeout}, fresh, freshEnv)
}

func (s *session) callAt(r callRequest, base, envName string) (*url.URL, string, callAnswer, error) {
	u, err := callTarget(base, r.path)
	if err != nil {
		return nil, "", callAnswer{}, err
	}
	a, _, err := s.sendCall(r.hc, r.method, u, r.header, r.body, r.token, r.key, r.timeout)
	return u, envName, a, err
}

func callTarget(base, path string) (*url.URL, error) {
	b, baseErr := url.Parse(base)
	p, pathErr := url.Parse(path)
	return targetOf(base, path, b, baseErr, p, pathErr)
}

func (s *session) sendCall(hc *http.Client, method string, u *url.URL, header http.Header, body []byte, token string, key ed25519.PrivateKey, timeout time.Duration) (callAnswer, bool, error) {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return callAnswer{}, false, unmadeCall(err)
	}
	req.Header = signedHeader(header, token, signatureOf(key, req, body, token))
	resp, err := hc.Do(req)
	if err != nil {
		late := timedOut(err)
		return callAnswer{}, !late && unreached(err), unansweredCall(method, u, timeout, late, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, callAnswerLimit+1))
	if err != nil {
		return callAnswer{}, false, cutOffAnswer(u, resp.StatusCode, err)
	}
	return answerOf(resp.StatusCode, resp.Header, raw), false, nil
}

func signatureOf(key ed25519.PrivateKey, req *http.Request, body []byte, token string) string {
	if key == nil {
		return ""
	}
	return tokensig.Sign(key, req.Method, req.URL.RequestURI(), time.Now(), body, token)
}

func timedOut(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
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

func callHTTPClient(timeout time.Duration) *http.Client {
	hc := runhttp.Client(timeout)
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return hc
}

func printCallBody(w io.Writer, a callAnswer) {
	var out bytes.Buffer
	err := json.Indent(&out, a.Body, "", "  ")
	_, _ = io.WriteString(w, callBodyText(a, out.String(), err))
}

func (s *session) saveCallAnswer(path, org, app, envName, method, url string, a callAnswer) error {
	if err := os.WriteFile(underDir(s.env.Dir, path), a.Body, 0o600); err != nil {
		return unsavedAnswer(path, err)
	}
	if refused := truncatedSave(path, a); refused != nil {
		return refused
	}
	site := callSite{org: org, app: app, envName: envName, method: method, url: url}
	s.printer.Result(site.result(a, map[string]any{"output": path, "bytes": len(a.Body)}), func(w io.Writer) { fmt.Fprintf(w, "Saved %d bytes to %s.\n", len(a.Body), path) })
	s.callStatus(site, a)
	return nil
}

func (s *session) callStatus(site callSite, a callAnswer) {
	if !s.printer.Quiet {
		fmt.Fprint(s.env.Stderr, site.line(a))
	}
}

func (s *session) callAnswered(outFile, org, app, envName, method, url string, a callAnswer) error {
	saving := outFile != ""
	if saving {
		return s.saveCallAnswer(outFile, org, app, envName, method, url, a)
	}
	site := callSite{org: org, app: app, envName: envName, method: method, url: url}
	s.printer.Result(site.result(a, map[string]any{"body": a.bodyValue(), "truncated": a.Truncated}), func(w io.Writer) { printCallBody(w, a) })
	s.callStatus(site, a)
	return nil
}

func (s *session) callBatchOne(addr *callAddressResolver, hc *http.Client, it callBatchItem, token string, key ed25519.PrivateKey, timeout time.Duration) map[string]any {
	if it.Err != nil {
		return callBatchResult(it, callAnswer{}, it.Err)
	}
	u, _, a, err := s.callOnce(addr, hc, it.Method, it.Path, it.Header, it.Body, token, key, timeout)
	return callBatchResult(it, a, sentOutcome(it.Method, u, a, err))
}

func (s *session) callBatch(from, environment string, timeout time.Duration, parallel int) error {
	b, err := s.prepareBatch(from, environment, timeout)
	if err != nil {
		return err
	}
	started := time.Now()
	results := s.sendBatch(b, parallel)
	return s.batchOutcome(b, results, time.Since(started).Round(time.Millisecond))
}

type preparedBatch struct {
	items    []callBatchItem
	token    string
	key      ed25519.PrivateKey
	org, app string
	addr     *callAddressResolver
	hc       *http.Client
	timeout  time.Duration
}

func (s *session) prepareBatch(from, environment string, timeout time.Duration) (preparedBatch, error) {
	items, err := s.readCallBatch(from)
	if err != nil {
		return preparedBatch{}, err
	}
	token, key, err := s.callCredential()
	if err != nil {
		return preparedBatch{}, err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return preparedBatch{}, err
	}
	addr := s.callResolver(client, org, app, environment)
	if _, _, _, err := addr.address(); err != nil {
		return preparedBatch{}, err
	}
	return preparedBatch{items: items, token: token, key: key, org: org, app: app, addr: addr, hc: callHTTPClient(timeout), timeout: timeout}, nil
}

func (s *session) sendBatch(b preparedBatch, parallel int) []map[string]any {
	slots := lo.Times(len(b.items), func(int) chan map[string]any { return make(chan map[string]any, 1) })
	finished := make(chan struct{})
	run.Spawn(s.ctx, "whisk call --batch", func(ctx context.Context) error {
		defer close(finished)
		return run.Each(ctx, parallel, lo.Range(len(b.items)), func(_ context.Context, i int) error {
			slots[i] <- s.callBatchOne(b.addr, b.hc, b.items[i], b.token, b.key, b.timeout)
			return nil
		})
	})

	enc := json.NewEncoder(s.env.Stdout)
	enc.SetEscapeHTML(false)
	results := lo.Map(b.items, func(_ callBatchItem, i int) map[string]any {
		answer := <-slots[i]
		_ = enc.Encode(answer)
		return answer
	})
	<-finished
	return results
}

func (s *session) batchOutcome(b preparedBatch, results []map[string]any, took time.Duration) error {
	failed, summary := batchSummary(b.items, results)
	if !s.printer.Quiet {
		fmt.Fprint(s.env.Stderr, batchStatusLine(len(b.items), b.org, b.app, took, len(failed)))
	}
	if summary != nil {
		return summary
	}
	if s.printer.JSON {
		s.printer.Result(map[string]any{"org": b.org, "app": b.app, "requests": len(b.items), "failed": 0, "ms": took.Milliseconds()}, nil)
	}
	return nil
}
