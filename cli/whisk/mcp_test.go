package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/contract"
)

func TestToolArgv(t *testing.T) {
	tl := mcpTool{path: []string{"runs", "list"}, flagTypes: map[string]string{"function": "string", "since": "string", "verbose": "bool", "scopes": "list"}}
	argv, err := toolArgv(tl, map[string]any{"function": "nightly", "verbose": true, "scopes": []any{"a", "b"}, "args": []any{"x"}})
	must(t, err)
	if strings.Join(argv, " ") != "runs list --function=nightly --scopes=a --scopes=b --verbose --json -- x" {
		t.Fatalf("argv %q", strings.Join(argv, " "))
	}
	for name, args := range map[string]map[string]any{
		"a string for a bool":      {"verbose": "yes"},
		"a string for a list":      {"scopes": "a"},
		"a flag the command lacks": {"bogus": 1},
		"args that are not a list": {"args": "x"},
	} {
		if _, err := toolArgv(tl, args); err == nil {
			t.Errorf("%s should be refused", name)
		}
	}
	deploy := mcpTool{path: []string{"deploy"}, flagTypes: map[string]string{"no-wait": "bool", "force": "bool"}}
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"deploy does not wait by default", map[string]any{}, "deploy --no-wait --json --"},
		{"waiting is asked for", map[string]any{"no-wait": false}, "deploy --json --"},
		{"not waiting is asked for", map[string]any{"no-wait": true}, "deploy --no-wait --json --"},
		{"other flags keep the default", map[string]any{"force": true}, "deploy --force --no-wait --json --"},
	} {
		argv, err := toolArgv(deploy, c.args)
		if err != nil || strings.Join(argv, " ") != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, argv, err, c.want)
		}
	}
	other := mcpTool{path: []string{"logs"}, flagTypes: map[string]string{"no-wait": "bool"}}
	if argv, _ := toolArgv(other, map[string]any{}); strings.Contains(strings.Join(argv, " "), "--no-wait") {
		t.Errorf("a command that does not deploy was told not to wait: %q", argv)
	}
}

func byID(t *testing.T, out string) []map[string]any {
	t.Helper()
	var answers []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		if _, isNotification := m["method"]; isNotification {
			continue
		}
		answers = append(answers, m)
	}
	key := func(m map[string]any) float64 {
		if id, ok := m["id"].(float64); ok {
			return id
		}
		return 1 << 50
	}
	sort.SliceStable(answers, func(i, j int) bool { return key(answers[i]) < key(answers[j]) })
	return answers
}

func TestMCPLongCallDoesNotBlock(t *testing.T) {
	polled := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(polled) })
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, 202, map[string]any{"status": "pending"})
	}))
	defer srv.Close()
	store := &memStore{m: map[string]config.Credential{config.PendingProfile("default"): {PrivateKey: "kept", PendingCode: codeHash("dc-x"), ExpiresAt: time.Now().Add(5 * time.Minute)}}}
	var out, errb bytes.Buffer
	env := Env{Stdout: &out, Stderr: &errb, Dir: t.TempDir(), ConfigDir: t.TempDir(), Store: store, Getenv: func(k string) string {
		if k == "WHISK_API" {
			return srv.URL
		}
		return ""
	}}
	in, feed := io.Pipe()
	done := make(chan error)
	go func() { done <- newMCPServer(env, true).serve(context.Background(), in, &out) }()
	write := func(s string) {
		if _, err := io.WriteString(feed, s+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"login","arguments":{"resume":"dc-x"},"_meta":{"progressToken":"p1"}}}`)
	select {
	case <-polled:
	case <-time.After(10 * time.Second):
		t.Fatal("the call never started polling")
	}
	write(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	write(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	_ = feed.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cancelled call kept the server running")
	}
	answers := byID(t, out.String())
	if len(answers) != 1 || answers[0]["id"] != float64(2) {
		t.Fatalf("want only ping's answer, got %v", answers)
	}
	if !strings.Contains(out.String(), `"method":"notifications/progress"`) || !strings.Contains(out.String(), "Waiting for the human") || !strings.Contains(out.String(), `"progressToken":"p1"`) {
		t.Fatalf("no progress about the wait: %s", out.String())
	}
}

func TestMCPCuratedByDefault(t *testing.T) {
	root := newRoot(&session{env: Env{}})
	all := mcpToolsFor(root, true)
	curated := mcpToolsFor(newRoot(&session{env: Env{}}), false)
	names := map[string]bool{}
	for _, tl := range curated {
		names[tl.Name] = true
	}
	for name := range mcpCurated {
		if !names[name] {
			t.Errorf("the curated tool %s is no command", name)
		}
	}
	if len(curated) != len(mcpCurated) || len(curated) > 30 || len(all) <= len(curated) {
		t.Fatalf("curated %d of %d, all %d", len(curated), len(mcpCurated), len(all))
	}
}

func planOf(line string, tools []mcpTool) rpcPlan {
	return rpcPlanOf(json.Unmarshal, []byte(line), mcpResources(contract.SkillFiles()), tools, "9.9")
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not a map: %#v", v)
	}
	return m
}

func TestRPCPlanAnswers(t *testing.T) {
	tools := mcpToolsFor(newRoot(&session{env: Env{}}), true)
	init := planOf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, tools)
	result := asMap(t, init.Response.Result)
	if !init.Answer || init.Call != nil || string(init.ID) != "1" || string(init.Response.ID) != "1" || result["protocolVersion"] != mcpProtocolVersion ||
		asMap(t, result["serverInfo"])["name"] != "whisk" || asMap(t, result["serverInfo"])["version"] != "9.9" || result["instructions"] != mcpInstructions {
		t.Errorf("initialize: %+v", init)
	}
	if ping := planOf(`{"jsonrpc":"2.0","id":"a","method":"ping"}`, tools); !ping.Answer || string(ping.Response.ID) != `"a"` || len(asMap(t, ping.Response.Result)) != 0 {
		t.Errorf("ping: %+v", ping)
	}
	if tpl := planOf(`{"jsonrpc":"2.0","id":2,"method":"resources/templates/list"}`, tools); !tpl.Answer || asMap(t, tpl.Response.Result)["resourceTemplates"] == nil {
		t.Errorf("templates: %+v", tpl)
	}
	for _, line := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"notifications/cancelled"}`,
		`{"jsonrpc":"2.0","method":"ping"}`,
		`{"method":"ping"}`,
		`{"jsonrpc":"2.0","method":"no/such"}`,
	} {
		if p := planOf(line, tools); p.Answer || p.Call != nil {
			t.Errorf("%s should get no answer: %+v", line, p)
		}
	}
	for _, c := range []struct {
		name, line string
		code       int
	}{
		{"not JSON", `this is not json`, rpcParseError},
		{"no version", `{"id":4,"method":"ping"}`, rpcInvalidRequest},
		{"no method", `{"jsonrpc":"2.0","id":4}`, rpcInvalidRequest},
		{"an unknown method", `{"jsonrpc":"2.0","id":6,"method":"no/such"}`, rpcMethodNotFound},
		{"a read with no uri", `{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{}}`, rpcInvalidParams},
		{"a read of nothing", `{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"whisk://nope"}}`, -32002},
		{"a call with no name", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{}}`, rpcInvalidParams},
		{"an unknown tool", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"no_such_tool"}}`, rpcInvalidParams},
	} {
		p := planOf(c.line, tools)
		if !p.Answer || p.Call != nil || p.Response.Error == nil || p.Response.Error.Code != c.code || p.Response.Result != nil {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	if p := planOf(`this is not json`, tools); string(p.Response.ID) != "null" {
		t.Errorf("a parse error is answered to null: %s", p.Response.ID)
	}
	if p := planOf(`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"no_such_tool"}}`, tools); p.Response.Error.Data.(map[string]any)["name"] != "no_such_tool" {
		t.Errorf("%+v", p.Response.Error)
	}
}

func TestRPCPlanResourcesAndTools(t *testing.T) {
	tools := mcpToolsFor(newRoot(&session{env: Env{}}), true)
	list := asMap(t, planOf(`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`, tools).Response.Result)["resources"].([]mcpResource)
	uris := map[string]bool{}
	for _, r := range list {
		uris[r.URI] = true
	}
	for _, want := range []string{"whisk://contract/SKILL.md", "whisk://contract/errors.md", "whisk://contract/doctor-rules.md", "whisk://contract/headers.md", "whisk://contract/environment.md", "whisk://contract/whisk.schema.json", "whisk://contract/graph.schema.json", "whisk://contract/webhook-presets.yaml", "whisk://contract/workflows.md", "whisk://errors/NEEDS_HUMAN", "whisk://errors/BUILD_FAILED"} {
		if !uris[want] {
			t.Errorf("resource %s missing", want)
		}
	}
	skill := asMap(t, planOf(`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"whisk://contract/SKILL.md"}}`, tools).Response.Result)["contents"].([]map[string]any)[0]
	if skill["mimeType"] != "text/markdown" || !strings.Contains(skill["text"].(string), "whisk") || skill["uri"] != "whisk://contract/SKILL.md" {
		t.Errorf("SKILL.md: %v", skill)
	}
	needs := asMap(t, planOf(`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"whisk://errors/NEEDS_HUMAN"}}`, tools).Response.Result)["contents"].([]map[string]any)[0]
	if !strings.Contains(needs["text"].(string), "Status: - · Surface: cli") {
		t.Errorf("NEEDS_HUMAN section: %v", needs)
	}

	listed := asMap(t, planOf(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, tools).Response.Result)["tools"].([]mcpTool)
	byName := map[string]mcpTool{}
	for _, tl := range listed {
		byName[tl.Name] = tl
	}
	for _, want := range []string{"version", "doctor", "deploy", "runs_replay", "runs_cancel", "customers_invite", "db_url", "restore", "tokens_revoke", "update"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("tool %s missing", want)
		}
	}
	for _, no := range []string{"mcp", "completion", "help", "dev", "db_shell", "dev_tunnel"} {
		if _, ok := byName[no]; ok {
			t.Errorf("tool %s should not be offered", no)
		}
	}
	props := byName["deploy"].InputSchema["properties"].(map[string]any)
	if props["args"] == nil || props["env"].(map[string]any)["type"] != "string" || props["force"].(map[string]any)["type"] != "boolean" || props["org"] == nil {
		t.Fatalf("deploy schema: %v", props)
	}
	if props["json"] != nil || props["quiet"] != nil || props["help"] != nil || props["follow"] != nil {
		t.Fatal("--json, --quiet, --help and --follow are not tool arguments")
	}
	if byName["deploy"].InputSchema["additionalProperties"] != false || !strings.Contains(byName["deploy"].Description, "deploys_info") {
		t.Errorf("deploy: %v", byName["deploy"].InputSchema)
	}
	if scopes := byName["agent-token_create"].InputSchema["properties"].(map[string]any)["scopes"].(map[string]any); scopes["type"] != "array" {
		t.Fatalf("scopes schema: %v", scopes)
	}
	if byName["deploy"].flagTypes["no-wait"] != "bool" || byName["agent-token_create"].flagTypes["scopes"] != "list" {
		t.Errorf("flag types: %v %v", byName["deploy"].flagTypes, byName["agent-token_create"].flagTypes)
	}
}

func TestRPCPlanToolCall(t *testing.T) {
	tools := []mcpTool{{Name: "version", path: []string{"version"}}}
	p := planOf(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"version","arguments":{"x":1},"_meta":{"progressToken":"p1"}}}`, tools)
	if !p.Answer || p.Call == nil || p.Call.Tool.Name != "version" || p.Call.Args["x"] != float64(1) || p.Call.Token != "p1" || p.Response.Error != nil {
		t.Fatalf("%+v", p)
	}
	if got := withToolResult(p, map[string]any{"isError": false}); string(got.ID) != "5" || got.JSONRPC != "2.0" || got.Error != nil || got.Result.(map[string]any)["isError"] != false {
		t.Errorf("%+v", got)
	}
	quiet := planOf(`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"version"}}`, tools)
	if quiet.Answer || quiet.Call == nil || quiet.Call.Token != nil {
		t.Errorf("a call with no id runs and is not answered: %+v", quiet)
	}
	note := progressNote("p1", 2, "Waiting for the human")
	if note["method"] != "notifications/progress" || asMap(t, note["params"])["progressToken"] != "p1" || asMap(t, note["params"])["progress"] != 2 || asMap(t, note["params"])["message"] != "Waiting for the human" {
		t.Errorf("%v", note)
	}
}

func TestToolResult(t *testing.T) {
	for _, c := range []struct {
		name           string
		code           int
		stdout, stderr string
		text           string
		isError        bool
	}{
		{"output", 0, "{\"whisk_cli\":\"dev\"}\n", "", `{"whisk_cli":"dev"}`, false},
		{"output wins over the log", 0, "out\n", "progress\n", "out", false},
		{"an error is on stdout in JSON", 4, "{\"error\":{\"code\":\"AUTH_REQUIRED\"}}\n", "", `{"error":{"code":"AUTH_REQUIRED"}}`, true},
		{"the log when stdout is empty", 4, "  \n", " AUTH_REQUIRED \n", "AUTH_REQUIRED", true},
		{"nothing at all", 1, "", "", "", true},
	} {
		got := toolResult(c.code, c.stdout, c.stderr, []string{"whoami", "--json"})
		content := got["content"].([]map[string]any)
		meta := got["_meta"].(map[string]any)
		if got["isError"] != c.isError || content[0]["text"] != c.text || content[0]["type"] != "text" || meta["exit_code"] != c.code || strings.Join(meta["argv"].([]string), " ") != "whisk whoami --json" {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	failure := toolFailure(errors.New("bogus is not a flag of whisk version"))
	if failure["isError"] != true || failure["content"].([]map[string]any)[0]["text"] != "bogus is not a flag of whisk version" {
		t.Errorf("%v", failure)
	}
	env := Env{Dir: "/w", ConfigDir: "/c", GOOS: "linux", IsTerminal: true, Stdin: strings.NewReader("in")}
	var out, errb bytes.Buffer
	got := toolEnv(env, &out, &errb)
	if got.IsTerminal || got.Dir != "/w" || got.ConfigDir != "/c" || got.GOOS != "linux" || got.Stdout != &out || got.Stderr != &errb {
		t.Errorf("%+v", got)
	}
	if b, _ := io.ReadAll(got.Stdin); len(b) != 0 {
		t.Errorf("a tool call reads no input: %q", b)
	}
}

func TestCompleteLines(t *testing.T) {
	for _, c := range []struct {
		pending string
		lines   []string
		rest    string
	}{
		{"", nil, ""},
		{"build", nil, "build"},
		{"build\n", []string{"build"}, ""},
		{" build \r\n\n  \nstart\nrun", []string{"build", "start"}, "run"},
	} {
		got := completeLines([]byte(c.pending))
		if !slices.Equal(got.lines, c.lines) || string(got.rest) != c.rest {
			t.Errorf("completeLines(%q) = %q %q", c.pending, got.lines, got.rest)
		}
	}
}
