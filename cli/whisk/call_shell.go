//purity:shell

package whisk

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run"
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
	body, header, err := callBodyPlan(o.Data, raw, header)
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
	u, envName, a, err := s.callOnce(addr, hc, method, path, header, body, token, key, o.Timeout)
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
	u, err = callTarget(fresh, path)
	if err != nil {
		return nil, "", callAnswer{}, err
	}
	a, _, err = s.sendCall(hc, method, u, header, body, token, key, timeout)
	return u, freshEnv, a, err
}

func (r *callAddressResolver) refresh(was string) (url, env string, changed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	lookup := refreshLookup(r.cached, r.refreshed)
	if lookup {
		r.refreshed = true
		if err := r.lookup(); err != nil {
			return "", "", false
		}
	}
	return r.url, r.name, addressChanged(was, r.url)
}

func (s *session) callBatchOne(addr *callAddressResolver, hc *http.Client, it callBatchItem, token string, key ed25519.PrivateKey, timeout time.Duration) map[string]any {
	if it.Err != nil {
		return callBatchResult(it, callAnswer{}, it.Err)
	}
	u, _, a, err := s.callOnce(addr, hc, it.Method, it.Path, it.Header, it.Body, token, key, timeout)
	return callBatchResult(it, a, sentOutcome(it.Method, u, a, err))
}

func (s *session) callBatch(from, environment string, timeout time.Duration, parallel int) error {
	items, err := s.readCallBatch(from)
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
	addr := s.callResolver(client, org, app, environment)
	if _, _, _, err := addr.address(); err != nil {
		return err
	}
	hc := callHTTPClient(timeout)
	started := time.Now()

	slots := lo.Times(len(items), func(int) chan map[string]any { return make(chan map[string]any, 1) })
	finished := make(chan struct{})
	run.Spawn(s.ctx, "whisk call --batch", func(ctx context.Context) error {
		defer close(finished)
		return run.Each(ctx, parallel, lo.Range(len(items)), func(_ context.Context, i int) error {
			slots[i] <- s.callBatchOne(addr, hc, items[i], token, key, timeout)
			return nil
		})
	})

	enc := json.NewEncoder(s.env.Stdout)
	enc.SetEscapeHTML(false)
	results := lo.Map(items, func(_ callBatchItem, i int) map[string]any {
		answer := <-slots[i]
		_ = enc.Encode(answer)
		return answer
	})
	<-finished

	took := time.Since(started).Round(time.Millisecond)
	failed, summary := batchSummary(items, results)
	if !s.printer.Quiet {
		fmt.Fprint(s.env.Stderr, batchStatusLine(len(items), org, app, took, len(failed)))
	}
	if summary != nil {
		return summary
	}
	if s.printer.JSON {
		s.printer.Result(map[string]any{"org": org, "app": app, "requests": len(items), "failed": 0, "ms": took.Milliseconds()}, nil)
	}
	return nil
}
