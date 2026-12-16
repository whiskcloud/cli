package whisk

import (
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/samber/lo"
)

type toolCall struct {
	Tool  mcpTool
	Args  map[string]any
	Token any
}

type rpcPlan struct {
	ID       json.RawMessage
	Response rpcResponse
	Answer   bool
	Call     *toolCall
}

func rpcPlanOf(unmarshal func([]byte, any) error, line []byte, resources []mcpResource, tools []mcpTool, version string) rpcPlan {
	var req rpcRequest
	if err := unmarshal(line, &req); err != nil {
		null := json.RawMessage("null")
		return rpcPlan{ID: null, Answer: true, Response: rpcResponse{JSONRPC: "2.0", ID: null, Error: &rpcError{Code: rpcParseError, Message: "The message is not JSON: " + err.Error()}}}
	}
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "2.0" || req.Method == "" {
		return rpcPlan{ID: req.ID, Answer: !notification, Response: rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: rpcInvalidRequest, Message: "A request needs jsonrpc \"2.0\" and a method."}}}
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return rpcPlan{ID: req.ID}
	}
	result, rpcErr, call := rpcDispatch(unmarshal, req.Method, req.Params, resources, tools, version)
	return rpcPlan{ID: req.ID, Answer: !notification, Call: call, Response: rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}}
}

func rpcDispatch(unmarshal func([]byte, any) error, method string, params json.RawMessage, resources []mcpResource, tools []mcpTool, version string) (any, *rpcError, *toolCall) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{"resources": map[string]any{"listChanged": false}, "tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "whisk", "version": version},
			"instructions":    mcpInstructions,
		}, nil, nil
	case "ping":
		return map[string]any{}, nil, nil
	case "resources/list":
		return map[string]any{"resources": resources}, nil, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []any{}}, nil, nil
	case "resources/read":
		return resourceRead(unmarshal, params, resources)
	case "tools/list":
		return map[string]any{"tools": tools}, nil, nil
	case "tools/call":
		return toolCallOf(unmarshal, params, tools)
	}
	return nil, &rpcError{Code: rpcMethodNotFound, Message: "Unknown method " + method + "."}, nil
}

func resourceRead(unmarshal func([]byte, any) error, params json.RawMessage, resources []mcpResource) (any, *rpcError, *toolCall) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := unmarshal(params, &p); err != nil || p.URI == "" {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "resources/read needs a uri."}, nil
	}
	r, found := lo.Find(resources, func(r mcpResource) bool { return r.URI == p.URI })
	if !found {
		return nil, &rpcError{Code: -32002, Message: "No resource at " + p.URI + ".", Data: map[string]any{"uri": p.URI}}, nil
	}
	return map[string]any{"contents": []map[string]any{{"uri": r.URI, "mimeType": r.MimeType, "text": r.text}}}, nil, nil
}

func toolCallOf(unmarshal func([]byte, any) error, params json.RawMessage, tools []mcpTool) (any, *rpcError, *toolCall) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
		Meta      struct {
			ProgressToken any `json:"progressToken"`
		} `json:"_meta"`
	}
	if err := unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "tools/call needs a name."}, nil
	}
	t, found := lo.Find(tools, func(t mcpTool) bool { return t.Name == p.Name })
	if !found {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "No tool named " + p.Name + ".", Data: map[string]any{"name": p.Name}}, nil
	}
	return nil, nil, &toolCall{Tool: t, Args: p.Arguments, Token: p.Meta.ProgressToken}
}

func progressNote(token any, n int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progressToken": token, "progress": n, "message": message}}
}

func withToolResult(plan rpcPlan, result map[string]any) rpcResponse {
	return rpcResponse{JSONRPC: "2.0", ID: plan.ID, Result: result}
}

func toolFailure(err error) map[string]any {
	return map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}}
}

func toolResult(code int, stdout, stderr string, argv []string) map[string]any {
	text := strings.TrimSpace(stdout)
	if text == "" {
		text = strings.TrimSpace(stderr)
	}
	return map[string]any{
		"isError": code != 0,
		"content": []map[string]any{{"type": "text", "text": text}},
		"_meta":   map[string]any{"exit_code": code, "argv": slices.Concat([]string{"whisk"}, argv)},
	}
}

func toolEnv(env Env, stdout, stderr io.Writer) Env {
	return Env{
		Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
		Getenv: env.Getenv, Dir: env.Dir, IsTerminal: false, ReadHidden: env.ReadHidden,
		ConfigDir: env.ConfigDir, Store: env.Store, Git: env.Git, Executable: env.Executable,
		TryBinary: env.TryBinary, GOOS: env.GOOS, Now: env.Now, RetryWait: env.RetryWait,
		ReportMisses: env.ReportMisses, SetupGit: env.SetupGit,
	}
}

const mcpInstructions = "Read whisk://contract/SKILL.md first. Every tool runs the whisk CLI with --json and returns its output; exit codes: 0 ok, 1 error (read code and fix), 2 a human must act (show them the URL), 3 validation, 4 not signed in or not allowed (read code: AUTH_REQUIRED means call login, AGENT_CATEGORY or FORBIDDEN_ROLE means ask the human), 5 unavailable, 6 deploy failed. login answers at once with the URL and code for the human (exit 2); once they approve, call login with resume set to the device_code. deploy, rollback, envs_start and apps_restart return once the deploy is queued: follow it with deploys_info. Calls run side by side, and a call made with a progressToken reports what it is doing as it goes. Whenever Whisk gets in your way, call feedback_send: the Whisk team reads every piece."
