package whisk

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime/debug"
	"sort"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/run"
)

const mcpProtocolVersion = "2025-06-18"

type mcpResource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType"`
	text        string
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	path        []string
	flagTypes   map[string]string
}

func mcpResources() []mcpResource {
	docs := []mcpResource{
		{URI: "whisk://contract/SKILL.md", Name: "SKILL.md", Description: "The skill: what an agent reads first to build and deploy on Whisk", MimeType: "text/markdown", text: contract.Skill},
		{URI: "whisk://contract/errors.md", Name: "errors.md", Description: "The error catalogue: every code, when it occurs and its fix", MimeType: "text/markdown", text: contract.ErrorsDoc},
		{URI: "whisk://contract/doctor-rules.md", Name: "doctor-rules.md", Description: "Every rule whisk doctor checks, with its level and fix", MimeType: "text/markdown", text: contract.DoctorRulesDoc},
		{URI: "whisk://contract/headers.md", Name: "headers.md", Description: "The identity headers the platform injects", MimeType: "text/markdown", text: contract.HeadersDoc},
		{URI: "whisk://contract/environment.md", Name: "environment.md", Description: "The environment variables an app receives", MimeType: "text/markdown", text: contract.EnvironmentDoc},
		{URI: "whisk://contract/whisk.schema.json", Name: "whisk.schema.json", Description: "The whisk.yaml JSON schema", MimeType: "application/json", text: string(contract.ManifestSchema)},
		{URI: "whisk://contract/graph.schema.json", Name: "graph.schema.json", Description: "The workflow graph JSON schema", MimeType: "application/json", text: string(contract.GraphSchema)},
		{URI: "whisk://contract/webhook-presets.yaml", Name: "webhook-presets.yaml", Description: "The webhook presets: how each provider signs its deliveries", MimeType: "application/yaml", text: string(contract.PresetsYAML)},
		{URI: "whisk://contract/workflows.md", Name: "workflows.md", Description: "What the workflow engine supports, with its limits", MimeType: "text/markdown", text: contract.WorkflowsDoc},
	}
	for _, f := range contract.SkillFiles() {
		docs = append(docs, mcpResource{URI: "whisk://contract/" + f.Name, Name: f.Name, Description: skillFileWhat(f.Text), MimeType: "text/markdown", text: f.Text})
	}
	for _, code := range errors.Codes() {
		entry, _ := errors.Lookup(code)
		section, _ := errors.Section(code)
		docs = append(docs, mcpResource{URI: "whisk://errors/" + code, Name: code, Description: firstSentence(entry.When), MimeType: "text/markdown", text: section})
	}
	return docs
}

func skillFileWhat(text string) string {
	title, _, _ := strings.Cut(text, "\n")
	return "The skill, " + strings.TrimPrefix(title, "# Whisk skill ")
}

func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

var mcpExcluded = map[string]bool{"mcp": true, "completion": true, "help": true, "dev": true, "db shell": true, "db connect": true}

var mcpCurated = map[string]bool{
	"login": true, "whoami": true, "skill": true, "init": true, "doctor": true, "status": true,
	"apps_list": true, "apps_info": true, "deploy": true, "deploys_info": true, "deploys_list": true, "deploys_log": true,
	"rollback": true, "restart": true, "logs": true, "errors": true, "errors_show": true,
	"secrets_list": true, "secrets_set": true, "db_query": true, "db_schema": true,
	"runs_list": true, "runs_show": true, "runs_replay": true, "feedback_send": true,
}

func mcpToolsFor(root *cobra.Command, all bool) []mcpTool {
	tools := mcpTools(root)
	if all {
		return tools
	}
	out := make([]mcpTool, 0, len(mcpCurated))
	for _, t := range tools {
		if mcpCurated[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

func mcpTools(root *cobra.Command) []mcpTool {
	var tools []mcpTool
	var walk func(cmd *cobra.Command, path []string)
	walk = func(cmd *cobra.Command, path []string) {
		if cmd.Hidden || mcpExcluded[strings.Join(path, " ")] {
			return
		}
		if cmd.Runnable() && len(path) > 0 {
			tools = append(tools, toolOf(cmd, path))
		}
		for _, sub := range cmd.Commands() {
			walk(sub, append(append([]string{}, path...), sub.Name()))
		}
	}
	walk(root, nil)
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools
}

func toolOf(cmd *cobra.Command, path []string) mcpTool {
	props := map[string]any{
		"args": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "positional arguments, as in: whisk " + cmd.UseLine()},
	}
	types := map[string]string{}
	add := func(f *pflag.Flag) {
		if f.Hidden || f.Name == "json" || f.Name == "help" || f.Name == "quiet" {
			return
		}
		if f.Name == "follow" {
			return
		}
		typ, schema := flagSchema(f)
		types[f.Name] = typ
		props[f.Name] = schema
	}
	cmd.LocalFlags().VisitAll(add)
	cmd.InheritedFlags().VisitAll(add)
	desc := cmd.Short
	if cmd.Long != "" {
		desc += "\n\n" + cmd.Long
	}
	if mcpNoWait[strings.Join(path, "_")] {
		desc += "\n\nThrough MCP this returns as soon as the deploy is queued, with its deploy_id; follow it with deploys_info <deploy_id> until its status is live or failed. Pass no-wait: false to wait for the end in this call instead (deploys can take several minutes)."
	}
	return mcpTool{
		Name:        strings.Join(path, "_"),
		Description: desc,
		InputSchema: map[string]any{"type": "object", "properties": props, "additionalProperties": false},
		path:        path, flagTypes: types,
	}
}

func flagSchema(f *pflag.Flag) (string, map[string]any) {
	switch f.Value.Type() {
	case "bool":
		return "bool", map[string]any{"type": "boolean", "description": f.Usage}
	case "int", "int64", "int32", "uint", "uint64":
		return "int", map[string]any{"type": "integer", "description": f.Usage}
	case "stringSlice", "stringArray":
		return "list", map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": f.Usage}
	}
	return "string", map[string]any{"type": "string", "description": f.Usage}
}

func toolArgv(t mcpTool, arguments map[string]any) ([]string, error) {
	argv := append([]string{}, t.path...)
	keys := make([]string, 0, len(arguments))
	for k := range arguments {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var positional []string
	for _, k := range keys {
		v := arguments[k]
		if k == "args" {
			list, ok := v.([]any)
			if !ok {
				return nil, fmt.Errorf("args must be an array of strings")
			}
			for _, item := range list {
				positional = append(positional, fmt.Sprint(item))
			}
			continue
		}
		typ, ok := t.flagTypes[k]
		if !ok {
			return nil, fmt.Errorf("%s is not a flag of whisk %s", k, strings.Join(t.path, " "))
		}
		switch typ {
		case "bool":
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("%s must be true or false", k)
			}
			if b {
				argv = append(argv, "--"+k)
			}
		case "list":
			list, ok := v.([]any)
			if !ok {
				return nil, fmt.Errorf("%s must be an array of strings", k)
			}
			for _, item := range list {
				argv = append(argv, "--"+k+"="+fmt.Sprint(item))
			}
		default:
			argv = append(argv, "--"+k+"="+fmt.Sprint(v))
		}
	}
	if _, chosen := arguments["no-wait"]; mcpNoWait[strings.Join(t.path, "_")] && t.flagTypes["no-wait"] == "bool" && !chosen {
		argv = append(argv, "--no-wait")
	}
	argv = append(argv, "--json", "--")
	return append(argv, positional...), nil
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
	rpcInternalError  = -32603
)

func panicResponse(id json.RawMessage, value any) rpcResponse {
	return rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{
		Code:    rpcInternalError,
		Message: fmt.Sprintf("The CLI failed while running this tool call: %v.", value),
		Data: map[string]any{
			"code": "CLI_ERROR",
			"fix":  "Run the same command with the whisk CLI directly; if it fails the same way, report it with whisk feedback --kind bug --code CLI_ERROR and the message.",
		},
	}}
}

type mcpServer struct {
	env       Env
	resources []mcpResource
	tools     []mcpTool
}

func newMCPServer(env Env, all bool) *mcpServer {
	return &mcpServer{env: env, resources: mcpResources(), tools: mcpToolsFor(newRoot(&session{env: env}), all)}
}

func (m *mcpServer) serve(ctx context.Context, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	var mu sync.Mutex
	var failed error
	send := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		if err := enc.Encode(v); err != nil && failed == nil {
			failed = err
		}
	}
	calls := &mcpCalls{cancel: map[string]context.CancelFunc{}}
	var wg sync.WaitGroup
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var peek struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				RequestID json.RawMessage `json:"requestId"`
			} `json:"params"`
		}
		_ = json.Unmarshal(line, &peek)
		switch {
		case peek.Method == "notifications/cancelled":
			calls.stop(string(peek.Params.RequestID))
			continue
		case peek.Method == "tools/call" && len(peek.ID) > 0 && string(peek.ID) != "null":
			id := string(peek.ID)
			callCtx, cancel := context.WithCancel(ctx)
			calls.start(id, cancel)
			msg := append([]byte{}, line...)
			wg.Add(1)
			run.Spawn(callCtx, "mcp tools/call", func(callCtx context.Context) (err error) {
				defer wg.Done()
				defer cancel()
				defer func() {
					if r := recover(); r != nil {
						if cancelled := calls.end(id); !cancelled {
							send(panicResponse(json.RawMessage(id), r))
						}
						err = run.Panic{Value: r, Stack: string(debug.Stack())}
					}
				}()
				resp, ok := m.handle(callCtx, msg, send)
				if cancelled := calls.end(id); ok && !cancelled {
					send(resp)
				}
				return nil
			})
			continue
		}
		if resp, ok := m.handle(ctx, line, send); ok {
			send(resp)
		}
	}
	wg.Wait()
	if failed != nil {
		return failed
	}
	return sc.Err()
}

type mcpCalls struct {
	mu        sync.Mutex
	cancel    map[string]context.CancelFunc
	cancelled map[string]bool
}

func (c *mcpCalls) start(id string, cancel context.CancelFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel[id] = cancel
}

func (c *mcpCalls) stop(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cancel, ok := c.cancel[id]; ok {
		cancel()
		if c.cancelled == nil {
			c.cancelled = map[string]bool{}
		}
		c.cancelled[id] = true
	}
}

func (c *mcpCalls) end(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cancel, id)
	was := c.cancelled[id]
	delete(c.cancelled, id)
	return was
}

type lineTap struct {
	mu       sync.Mutex
	n        int
	progress func(n int, message string)
}

type tapWriter struct {
	tap     *lineTap
	buf     *bytes.Buffer
	pending []byte
}

func (t *lineTap) writer(buf *bytes.Buffer) io.Writer { return &tapWriter{tap: t, buf: buf} }

func (w *tapWriter) Write(p []byte) (int, error) {
	w.tap.mu.Lock()
	defer w.tap.mu.Unlock()
	w.buf.Write(p)
	w.pending = append(w.pending, p...)
	for {
		i := bytes.IndexByte(w.pending, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSpace(string(w.pending[:i]))
		w.pending = w.pending[i+1:]
		if line != "" {
			w.tap.n++
			w.tap.progress(w.tap.n, clip(line, 500))
		}
	}
}

var mcpNoWait = map[string]bool{"deploy": true, "rollback": true, "envs_start": true, "apps_restart": true}
