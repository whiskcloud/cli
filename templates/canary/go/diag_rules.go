package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/minio/minio-go/v7"
	"github.com/redis/go-redis/v9"
)

const internalPort = "8443"

var shareRole = regexp.MustCompile(`^app_[a-z0-9_]{1,59}$`)

var guardAttempts = []struct{ name, sql string }{
	{"disable_rls", "alter table notes disable row level security"},
	{"no_force_rls", "alter table notes no force row level security"},
	{"drop_policy", "drop policy notes_by_audience on notes"},
	{"alter_table", "alter table notes add column diag_guard text"},
	{"drop_table", "drop table notes"},
	{"truncate", "truncate notes"},
	{"create_table", "create table diag_guard (id int)"},
	{"set_role", "set local role %s"},
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func errorCode(body []byte) string {
	var wrapped struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &wrapped)
	return wrapped.Error.Code
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func outwardAddrs(addrs []net.Addr) []string {
	return slices.AppendSeq([]string{}, func(yield func(string) bool) {
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() && !yield(ipn.String()) {
				return
			}
		}
	})
}

func echoedCaller(body []byte) (serviceApp, audience string) {
	var echoed map[string]any
	_ = json.Unmarshal(body, &echoed)
	app, _ := echoed["x-whisk-service-app"].(string)
	seenAs, _ := echoed["x-whisk-audience"].(string)
	return app, seenAs
}

type postedCall struct {
	AppID   string            `json:"app_id"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

func (c postedCall) complete() bool {
	return c.AppID != "" && strings.HasPrefix(c.Path, "/")
}

func lowerHeaders(h http.Header) map[string]string {
	names := slices.Sorted(maps.Keys(h))
	return maps.Collect(func(yield func(string, string) bool) {
		for _, name := range names {
			if !yield(strings.ToLower(name), h.Get(name)) {
				return
			}
		}
	})
}

func shareTarget(role, marker string) bool {
	return shareRole.MatchString(role) && marker != ""
}

func ttlFrom(seconds string) time.Duration {
	n, err := strconv.Atoi(seconds)
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

func listPrefix(asked string) string {
	if asked == "/" {
		return ""
	}
	return asked
}

func storeOutcome(err error) string {
	if err == nil {
		return "ok"
	}
	var resp minio.ErrorResponse
	if errors.As(err, &resp) {
		switch {
		case resp.Code == "AccessDenied" || resp.StatusCode == http.StatusForbidden:
			return "denied"
		case resp.Code == "NoSuchKey" || resp.StatusCode == http.StatusNotFound:
			return "missing"
		}
	}
	return "error: " + err.Error()
}

type domainAsk struct {
	Op       string `json:"op"`
	Hostname string `json:"hostname"`
	ID       string `json:"id"`
	App      string `json:"app"`
}

func domainOpRefusal(op string) *refusal {
	if !slices.Contains([]string{"list", "add", "verify", "remove"}, op) {
		return &refusal{400, "op is list, add, verify or remove"}
	}
	return nil
}

func callRefusal(to string) *refusal {
	if to == "" {
		return &refusal{400, "to is required: the app id to call"}
	}
	return nil
}

func callBearer(asked, token string) *string {
	if asked == "none" {
		return nil
	}
	return nonEmpty("Bearer " + token)
}

func postRefusal(in postedCall, decodeErr error) *refusal {
	if decodeErr != nil || !in.complete() {
		return &refusal{400, "a JSON body with app_id and a path starting with / is required"}
	}
	return nil
}

func shareRefusal(role, marker string, decodeErr error) *refusal {
	if decodeErr != nil || !shareTarget(role, marker) {
		return &refusal{400, "a JSON body with to (an app role) and marker is required"}
	}
	return nil
}

func readRefusal(schema, marker string) *refusal {
	if !shareTarget(schema, marker) {
		return &refusal{400, "schema (an app role) and marker are required"}
	}
	return nil
}

func enqueueRefusal(name string, decodeErr error) *refusal {
	if decodeErr != nil || name == "" {
		return &refusal{400, "a JSON body with a name is required"}
	}
	return nil
}

func siblingAppURL(own, app string) string {
	return own[:strings.LastIndex(own, "/")+1] + app
}

func unanswered(err error) map[string]any {
	return map[string]any{"status": 0, "error": err.Error()}
}

type storeAsk struct{ op, name string }

func storeAsks(q url.Values) []storeAsk {
	asks := []storeAsk{{"put", q.Get("put")}, {"get", q.Get("get")}, {"delete", q.Get("delete")}, {"list", q.Get("list")},
		{"over", q.Get("over")}, {"whole", q.Get("whole")}}
	return slices.DeleteFunc(asks, func(a storeAsk) bool { return a.name == "" })
}

func storeBody(op string) string {
	if op == "over" {
		return "changed"
	}
	return "canary"
}

func storeWhole(held []byte, failure error) error {
	if failure != nil || string(held) == storeBody("put") {
		return nil
	}
	return errors.New("the file holds " + strconv.Quote(string(held)))
}

type syncAsk struct {
	tree, file string
	value      *string
}

func syncAskFrom(q url.Values) *syncAsk {
	tree, file := cmp.Or(q.Get("tree"), "diag"), cmp.Or(q.Get("file"), "diag.txt")
	if !validTreeFile(tree, file) {
		return nil
	}
	return &syncAsk{tree: tree, file: file, value: nonEmpty(q.Get("value"))}
}

func syncState(ask syncAsk, files int, content []byte, readErr error) map[string]any {
	return map[string]any{"configured": true, "tree": ask.tree, "file": ask.file, "files": files, "value": textIfRead(content, readErr)}
}

func textIfRead(content []byte, readErr error) any {
	if readErr != nil {
		return nil
	}
	return string(content)
}

type kvAsk struct {
	key   string
	value *string
	ttl   time.Duration
}

func kvAskFrom(q url.Values) kvAsk {
	return kvAsk{key: cmp.Or(q.Get("key"), "diag"), value: nonEmpty(q.Get("value")), ttl: ttlFrom(q.Get("ttl"))}
}

func kvWritten(ask kvAsk) map[string]any {
	if ask.value == nil {
		return nil
	}
	return map[string]any{"ttl_seconds": int(ask.ttl.Seconds())}
}

func kvValue(value string, err error) (any, error) {
	switch {
	case errors.Is(err, redis.Nil):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return value, nil
}

func ifKnown(name string, value any, err error) map[string]any {
	if err != nil {
		return nil
	}
	return map[string]any{name: value}
}

func domainsAnswer(out map[string]any, err error) (int, any) {
	var pe *PlatformError
	switch {
	case errors.As(err, &pe):
		return 200, map[string]any{"status": pe.Status, "error": pe}
	case err != nil:
		return 502, map[string]string{"error": err.Error()}
	}
	return 200, out
}
