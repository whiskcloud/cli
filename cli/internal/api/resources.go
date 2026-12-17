//purity:shell

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	werrors "github.com/whisk-run/contract/errors"
)

type Environment = apitypes.Environment

type StartedPreview = apitypes.StartedPreview

type Secret = apitypes.Secret

type SecretVersion = apitypes.SecretVersion

type SecretRead = apitypes.SecretRead

type DeclareSecret = apitypes.DeclareSecretRequest

func orgPath(org string) string { return "/orgs/" + pathSeg(org) }

func (c *Client) DeclareSecret(ctx context.Context, org string, req DeclareSecret) (Secret, error) {
	return Send(ctx, c, endpoints.DeclareSecret, req, org)
}

func (c *Client) SecretVersions(ctx context.Context, org, name, app string) ([]SecretVersion, error) {
	return AllOf(ctx, c, endpoints.SecretVersions, endpoints.SecretVersionsQuery{App: app}, org, name)
}

func (c *Client) RollbackSecret(ctx context.Context, org, name string, version int, app string) (Secret, error) {
	return Send(ctx, c, endpoints.RollbackSecret, apitypes.RollbackSecretRequest{Version: version, AppID: app}, org, name)
}

type SharedSecret = apitypes.SharedSecret

func (c *Client) ShareSecret(ctx context.Context, org, name, app string) (SharedSecret, error) {
	return Send(ctx, c, endpoints.ShareSecret, apitypes.ShareSecretRequest{AppID: app}, org, name)
}

func (c *Client) SecretReads(ctx context.Context, org, name, app string, since time.Time) ([]SecretRead, error) {
	q := endpoints.SecretReadsQuery{App: app, Since: since.UTC().Format(time.RFC3339)}
	return AllOf(ctx, c, endpoints.SecretReads, q, org, name)
}

func (c *Client) DeleteSecret(ctx context.Context, org, name, app string) error {
	_, asked, err := ask(ctx, c, endpoints.DeleteSecret, endpoints.DeleteSecretQuery{App: app}, org, name)
	if err != nil {
		return err
	}
	return askedError(asked)
}

type Domain = apitypes.Domain

func (c *Client) SetMainAddress(ctx context.Context, org, app, hostname string) ([]Domain, error) {
	out, err := Send(ctx, c, endpoints.SetMainAddress, apitypes.MainAddressRequest{Hostname: hostname}, org, app)
	return out.Items, err
}

type Member = apitypes.Member

type Group = apitypes.Group

type Invite = apitypes.InviteRequest

type PersonRequest = apitypes.PersonRequest

func (c *Client) asking(ctx context.Context, method, path string, in, out any) (*PersonRequest, error) {
	var raw json.RawMessage
	status, err := c.do(ctx, method, path, in, &raw)
	if err != nil {
		return nil, err
	}
	if status == http.StatusAccepted {
		var asked apitypes.PersonRequestAnswer
		if err := json.Unmarshal(raw, &asked); err != nil || asked.Request.ID == "" {
			return nil, &Error{Status: status, Code: "PLATFORM_UNAVAILABLE", Message: method + " " + path + " answered 202 without the request it kept.", Fix: "Retry with backoff."}
		}
		return &asked.Request, nil
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, &Error{Status: status, Code: "PLATFORM_UNAVAILABLE", Message: method + " " + path + " answered with a body that is not the API's JSON.", Fix: "Retry with backoff."}
		}
	}
	return nil, nil
}

func ask[In, Out any](ctx context.Context, c *Client, r endpoints.Route[In, Out], in In, values ...string) (Out, *PersonRequest, error) {
	var out Out
	path, err := r.URL(values...)
	if err != nil {
		return out, nil, err
	}
	t := reflect.TypeFor[In]()
	path, body := sent(path, in, t == reflect.TypeFor[endpoints.None](), endpoints.Query(in), len(endpoints.QueryNames(t)) > 0)
	var dst any = &out
	if _, none := any(out).(endpoints.None); none {
		dst = nil
	}
	asked, err := c.asking(ctx, r.Method, strings.TrimPrefix(path, "/v1"), body, dst)
	return out, asked, err
}

func (c *Client) InviteMember(ctx context.Context, org string, req Invite) (Member, *PersonRequest, error) {
	return ask(ctx, c, endpoints.InviteMember, req, org)
}

func (c *Client) RemoveMember(ctx context.Context, org, id string) (*PersonRequest, error) {
	_, asked, err := ask(ctx, c, endpoints.RemoveMember, endpoints.None{}, org, id)
	return asked, err
}

type Grant = apitypes.Grant

type Access = apitypes.Access

func (c *Client) GetAccess(ctx context.Context, org, app string) (Access, error) {
	out, err := Call(ctx, c, endpoints.GetAccess, org, app)
	if out.Grants == nil {
		out.Grants = []Grant{}
	}
	return out, err
}

func (c *Client) SetAccess(ctx context.Context, org, app string, grants []Grant) (Access, *PersonRequest, error) {
	out, asked, err := ask(ctx, c, endpoints.SetAccess, apitypes.AccessRequest{Grants: grants}, org, app)
	if out.Grants == nil {
		out.Grants = []Grant{}
	}
	return out, asked, err
}

type Token = apitypes.Token

type DeployKey = apitypes.DeployKeyResponse

func (c *Client) CreateDeployKey(ctx context.Context, org, app, label string) (DeployKey, error) {
	return Send(ctx, c, endpoints.CreateDeployKey, apitypes.CreateDeployKeyRequest{Label: label}, org, app)
}

type Trigger = apitypes.Trigger

type Drift = apitypes.Drift

func Drifted(d Drift) bool { return len(d.Unexpected) > 0 || len(d.NeverRan) > 0 }

type Function = apitypes.WorkflowFunction

type Run = apitypes.Run

func Platform(e *werrors.Detail) bool {
	if e == nil {
		return false
	}
	if f, ok := e.Details["fault"].(string); ok {
		return f == "platform"
	}
	return strings.HasPrefix(e.Code, "PLATFORM_")
}

type Approval = apitypes.Approval

func (c *Client) ListFunctions(ctx context.Context, org, app string) ([]Function, error) {
	out, err := Call(ctx, c, endpoints.ListFunctions, org, app)
	return out.Items, err
}

func (c *Client) FunctionGraph(ctx context.Context, org, app, name string) (Function, error) {
	out, err := Call(ctx, c, endpoints.GetFunctionGraph, org, app, name)
	return out.Function, err
}

func (c *Client) SendEvent(ctx context.Context, org, app, name string, data map[string]any, dedupeKey string) (string, error) {
	out, err := Send(ctx, c, endpoints.EnqueueEvent, apitypes.EventRequest{Name: name, Data: data, DedupeKey: dedupeKey}, org, app)
	return out.ID, err
}

func (c *Client) RunsOfEvent(ctx context.Context, org, app, eventID string) ([]Run, error) {
	var out struct {
		Items []Run `json:"items"`
	}
	return out.Items, c.Do(ctx, http.MethodGet, appPath(org, app)+"/runs?event="+url.QueryEscape(eventID), nil, &out)
}

type RunFilter struct {
	Function string
	Status   string
	Since    time.Time
}

func (c *Client) ListRuns(ctx context.Context, org, app string, f RunFilter) ([]Run, error) {
	q := url.Values{}
	if f.Function != "" {
		q.Set("function", f.Function)
	}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if !f.Since.IsZero() {
		q.Set("since", f.Since.UTC().Format(time.RFC3339))
	}
	path := appPath(org, app) + "/runs"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return listAll[Run](ctx, c, path)
}

func (c *Client) ListApprovals(ctx context.Context, org, app, status string) ([]Approval, error) {
	out, err := Send(ctx, c, endpoints.ListAppApprovals, endpoints.ListAppApprovalsQuery{Status: status}, org, app)
	return out.Items, err
}

type Customer = apitypes.Customer

type Customers = apitypes.CustomerList

func (c *Client) ListCustomers(ctx context.Context, org, app string) (Customers, error) {
	out, err := Call(ctx, c, endpoints.ListCustomers, org, app)
	if out.Items == nil {
		out.Items = []Customer{}
	}
	return out, err
}

type (
	MediaLinks   = apitypes.MediaLinks
	MediaLinkKey = apitypes.MediaLinkKey
)

type AgentToken = apitypes.MintedToken

func (c *Client) CreateAgentToken(ctx context.Context, org, label string, scopes []string) (AgentToken, error) {
	return Send(ctx, c, endpoints.CreateAgentToken, apitypes.CreateAgentTokenRequest{Label: label, Scopes: scopes}, org)
}

type Source = apitypes.WebhookSource

type WebhookEvent = apitypes.WebhookEvent

type DeliveryError = apitypes.DeliveryError

func (c *Client) ListWebhooks(ctx context.Context, org, app string) ([]Source, error) {
	out, err := Call(ctx, c, endpoints.ListWebhooks, org, app)
	return out.Items, err
}

func (c *Client) WebhookEvents(ctx context.Context, org, app, name string, limit int) ([]WebhookEvent, error) {
	out, err := Send(ctx, c, endpoints.ListWebhookEvents, endpoints.ListWebhookEventsQuery{Limit: limit}, org, app, name)
	return out.Items, err
}

func (c *Client) ReplayWebhookEvent(ctx context.Context, org, app, name, eventID string) (WebhookEvent, error) {
	return Call(ctx, c, endpoints.ReplayWebhookEvent, org, app, name, eventID)
}

type Inbox = apitypes.Inbox

type InboxDomain = apitypes.InboxDomain

func (c *Client) AddInboxDomain(ctx context.Context, org, app, domain string) (InboxDomain, error) {
	return Send(ctx, c, endpoints.AddInboxDomain, apitypes.InboxDomainRequest{Domain: domain}, org, app)
}

type EmailDomain = apitypes.EmailDomain

func (c *Client) EmailDomains(ctx context.Context, org string) ([]EmailDomain, error) {
	return listAll[EmailDomain](ctx, c, orgPath(org)+"/email/domains")
}

type LogLine = apitypes.LogLine

type ErrorGroup = apitypes.ErrorGroup

type LogQuery struct {
	Env   string
	Grep  string
	Since string
	Limit int
}

func (q LogQuery) values() url.Values {
	v := url.Values{}
	if q.Env != "" {
		v.Set("env", q.Env)
	}
	if q.Grep != "" {
		v.Set("q", q.Grep)
	}
	if q.Since != "" {
		v.Set("since", q.Since)
	}
	if q.Limit > 0 {
		v.Set("limit", fmt.Sprint(q.Limit))
	}
	return v
}

func (c *Client) Logs(ctx context.Context, org, app string, q LogQuery) ([]LogLine, error) {
	out, err := Send(ctx, c, endpoints.GetLogs, endpoints.GetLogsQuery{Env: q.Env, Q: q.Grep, Since: q.Since, Limit: max(q.Limit, 0)}, org, app)
	return out.Items, err
}

func (c *Client) TailLogs(ctx context.Context, org, app string, q LogQuery, fn func([]LogLine) error) error {
	return c.followLines(ctx, func(since string) string {
		v := q.values()
		v.Set("stream", "true")
		if since != "" {
			v.Set("since", since)
		}
		return appPath(org, app) + "/logs?" + v.Encode()
	}, q.Since, fn)
}

func readLineEvents(r io.Reader, fn func([]LogLine) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	var data []string
	flush := func() error {
		if len(data) == 0 {
			return nil
		}
		raw := strings.Join(data, "\n")
		data = nil
		var batch []LogLine
		if err := json.Unmarshal([]byte(raw), &batch); err != nil {
			return nil
		}
		return fn(batch)
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case line == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if err := sc.Err(); err != nil {
		return &Unavailable{Err: err}
	}
	return nil
}

func (c *Client) ErrorGroups(ctx context.Context, org, app, query, since string, limit int) ([]ErrorGroup, error) {
	out, err := Send(ctx, c, endpoints.ListErrors, endpoints.ListErrorsQuery{Q: query, Since: since, Limit: limit}, org, app)
	return out.Items, err
}

type ErrorSample = apitypes.ErrorSample

type ErrorFrame = apitypes.ErrorFrame

type ErrorOccurrence = apitypes.ErrorOccurrence

func (c *Client) SetErrorStatus(ctx context.Context, org, app, id, status string) error {
	_, err := Send(ctx, c, endpoints.SetErrorStatus, apitypes.SetErrorStatusRequest{Status: status}, org, app, id)
	return err
}

type OrgDomain = apitypes.OrgDomain

type OrgDomainApp = apitypes.OrgDomainApp

type LogDestination = apitypes.LogDestination

type LogDestinations = apitypes.LogDestinationList

func (c *Client) TestLogDestination(ctx context.Context, org, id string) error {
	_, err := Call(ctx, c, endpoints.TestLogDestination, org, id)
	return err
}
