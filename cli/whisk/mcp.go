package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/samber/lo"

	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/errors"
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

func mcpResources(skills []contract.SkillFile) []mcpResource {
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
	skillDocs := lo.Map(skills, func(f contract.SkillFile, _ int) mcpResource {
		return mcpResource{URI: "whisk://contract/" + f.Name, Name: f.Name, Description: skillFileWhat(f.Text), MimeType: "text/markdown", text: f.Text}
	})
	errorDocs := lo.Map(errors.Codes(), func(code string, _ int) mcpResource {
		entry, _ := errors.Lookup(code)
		section, _ := errors.Section(code)
		return mcpResource{URI: "whisk://errors/" + code, Name: code, Description: firstSentence(entry.When), MimeType: "text/markdown", text: section}
	})
	return slices.Concat(docs, skillDocs, errorDocs)
}

func skillFileWhat(text string) string {
	title, _, _ := strings.Cut(text, "\n")
	return "The skill, " + strings.TrimPrefix(title, "# Whisk skill ")
}

func firstSentence(s string) string {
	joined := strings.Join(strings.Fields(s), " ")
	if i := strings.Index(joined, ". "); i > 0 {
		return joined[:i+1]
	}
	return joined
}

var mcpExcluded = map[string]bool{"mcp": true, "completion": true, "help": true, "dev": true, "db shell": true, "db connect": true}

var mcpCurated = map[string]bool{
	"login": true, "whoami": true, "skill": true, "init": true, "doctor": true, "status": true,
	"apps_list": true, "apps_info": true, "deploy": true, "deploys_info": true, "deploys_list": true, "deploys_log": true,
	"rollback": true, "restart": true, "logs": true, "errors": true, "errors_show": true,
	"secrets_list": true, "secrets_set": true, "db_query": true, "db_schema": true,
	"runs_list": true, "runs_show": true, "runs_replay": true, "feedback_send": true,
}

type toolSource struct {
	Path                 []string
	UseLine, Short, Long string
	Flags                []flagFact
}

type flagFact struct {
	Name, Type, Usage string
	Hidden            bool
}

func mcpSkips(hidden bool, path []string) bool {
	return hidden || mcpExcluded[strings.Join(path, " ")]
}

func offeredTools(tools []mcpTool, all bool) []mcpTool {
	if all {
		return tools
	}
	return slices.AppendSeq(make([]mcpTool, 0, len(mcpCurated)), func(yield func(mcpTool) bool) {
		for _, t := range tools {
			if mcpCurated[t.Name] && !yield(t) {
				return
			}
		}
	})
}

func sortedTools(tools []mcpTool) []mcpTool {
	return slices.SortedFunc(slices.Values(tools), func(a, b mcpTool) int { return strings.Compare(a.Name, b.Name) })
}

func offeredFlag(f flagFact) bool {
	switch f.Name {
	case "json", "help", "quiet", "follow":
		return false
	}
	return !f.Hidden
}

func toolOf(c toolSource) mcpTool {
	offered := lo.Filter(c.Flags, func(f flagFact, _ int) bool { return offeredFlag(f) })
	types := lo.SliceToMap(offered, func(f flagFact) (string, string) {
		typ, _ := flagSchema(f)
		return f.Name, typ
	})
	flagProps := lo.SliceToMap(offered, func(f flagFact) (string, any) {
		_, schema := flagSchema(f)
		return f.Name, schema
	})
	props := lo.Assign(map[string]any{
		"args": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "positional arguments, as in: whisk " + c.UseLine},
	}, flagProps)
	name := strings.Join(c.Path, "_")
	return mcpTool{
		Name:        name,
		Description: toolDescription(c.Short, c.Long, name),
		InputSchema: map[string]any{"type": "object", "properties": props, "additionalProperties": false},
		path:        c.Path, flagTypes: types,
	}
}

func toolDescription(short, long, name string) string {
	full := strings.Join(lo.Ternary(long != "", []string{short, long}, []string{short}), "\n\n")
	if mcpNoWait[name] {
		return full + "\n\nThrough MCP this returns as soon as the deploy is queued, with its deploy_id; follow it with deploys_info <deploy_id> until its status is live or failed. Pass no-wait: false to wait for the end in this call instead (deploys can take several minutes)."
	}
	return full
}

func flagSchema(f flagFact) (string, map[string]any) {
	switch f.Type {
	case "bool":
		return "bool", map[string]any{"type": "boolean", "description": f.Usage}
	case "int", "int64", "int32", "uint", "uint64":
		return "int", map[string]any{"type": "integer", "description": f.Usage}
	case "stringSlice", "stringArray":
		return "list", map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": f.Usage}
	}
	return "string", map[string]any{"type": "string", "description": f.Usage}
}

type argumentWords struct {
	flags, positional []string
	err               error
}

func toolArgv(t mcpTool, arguments map[string]any) ([]string, error) {
	words := lo.Map(slices.Sorted(maps.Keys(arguments)), func(k string, _ int) argumentWords {
		return wordsOf(t, k, arguments[k])
	})
	if bad, failed := lo.Find(words, func(w argumentWords) bool { return w.err != nil }); failed {
		return nil, bad.err
	}
	flags := lo.FlatMap(words, func(w argumentWords, _ int) []string { return w.flags })
	positional := lo.FlatMap(words, func(w argumentWords, _ int) []string { return w.positional })
	_, chosen := arguments["no-wait"]
	queued := mcpNoWait[strings.Join(t.path, "_")] && t.flagTypes["no-wait"] == "bool" && !chosen
	return slices.Concat(t.path, flags, lo.Ternary(queued, []string{"--no-wait"}, nil), []string{"--json", "--"}, positional), nil
}

func wordsOf(t mcpTool, k string, v any) argumentWords {
	if k == "args" {
		list, ok := v.([]any)
		if !ok {
			return argumentWords{err: fmt.Errorf("args must be an array of strings")}
		}
		return argumentWords{positional: lo.Map(list, func(item any, _ int) string { return fmt.Sprint(item) })}
	}
	typ, ok := t.flagTypes[k]
	if !ok {
		return argumentWords{err: fmt.Errorf("%s is not a flag of whisk %s", k, strings.Join(t.path, " "))}
	}
	switch typ {
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return argumentWords{err: fmt.Errorf("%s must be true or false", k)}
		}
		return argumentWords{flags: lo.Ternary(b, []string{"--" + k}, nil)}
	case "list":
		list, ok := v.([]any)
		if !ok {
			return argumentWords{err: fmt.Errorf("%s must be an array of strings", k)}
		}
		return argumentWords{flags: lo.Map(list, func(item any, _ int) string { return "--" + k + "=" + fmt.Sprint(item) })}
	}
	return argumentWords{flags: []string{"--" + k + "=" + fmt.Sprint(v)}}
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

type mcpRoute struct {
	Kind, ID, Cancels string
}

const (
	routeNothing = "nothing"
	routeCancel  = "cancel"
	routeCall    = "call"
	routeHandle  = "handle"
)

func routeOf(unmarshal func([]byte, any) error, line []byte) mcpRoute {
	if len(line) == 0 {
		return mcpRoute{Kind: routeNothing}
	}
	var peek struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			RequestID json.RawMessage `json:"requestId"`
		} `json:"params"`
	}
	_ = unmarshal(line, &peek)
	switch {
	case peek.Method == "notifications/cancelled":
		return mcpRoute{Kind: routeCancel, Cancels: string(peek.Params.RequestID)}
	case peek.Method == "tools/call" && len(peek.ID) > 0 && string(peek.ID) != "null":
		return mcpRoute{Kind: routeCall, ID: string(peek.ID)}
	}
	return mcpRoute{Kind: routeHandle}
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
