package main

import (
	"context"
	"encoding/json"
	"slices"
)

const mcpBodyLimit = 1 << 20

type noteStore interface {
	ListNotes(ctx context.Context, c Caller) ([]Note, error)
	InsertNote(ctx context.Context, c Caller, authorID, authorEmail, body string) (Note, error)
}

var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

var mcpTools = []map[string]any{
	{
		"name": "list_notes", "title": "List notes",
		"description": "Use to read the notes the signed-in person may see, newest first, and who the app sees as the caller.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
	},
	{
		"name": "add_note", "title": "Add a note",
		"description": "Use to write a note as the signed-in person.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"body"}, "properties": map[string]any{"body": map[string]any{"type": "string"}}},
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false},
	},
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func wellFormed(in rpcRequest) bool {
	return in.JSONRPC == "2.0" && in.Method != ""
}

func understood(in rpcRequest, decodeErr error) bool {
	return decodeErr == nil && wellFormed(in)
}

func mcpDescribe(in rpcRequest) (any, *rpcError) {
	switch in.Method {
	case "initialize":
		return initializeResult(in.Params), nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools}, nil
	}
	return nil, &rpcError{Code: -32601, Message: "no method " + in.Method}
}

type toolCall struct {
	Name      string `json:"name"`
	Arguments struct {
		Body string `json:"body"`
	} `json:"arguments"`
}

func toolCallFrom(params json.RawMessage) (toolCall, *rpcError) {
	var call toolCall
	if err := json.Unmarshal(params, &call); err != nil {
		return toolCall{}, &rpcError{Code: -32602, Message: "params are not a tool call"}
	}
	return call, nil
}

func protocolVersion(params json.RawMessage) string {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	if slices.Contains(mcpVersions, p.ProtocolVersion) {
		return p.ProtocolVersion
	}
	return mcpVersions[0]
}

func initializeResult(params json.RawMessage) map[string]any {
	return map[string]any{
		"protocolVersion": protocolVersion(params),
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": "whisk-go canary", "version": "1"},
	}
}

func toolResult(structured any, isError bool) map[string]any {
	text, _ := json.Marshal(structured)
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(text)}}, "structuredContent": structured, "isError": isError}
}

func toolAnswer(out any, err error) map[string]any {
	if err != nil {
		return toolFailure(err.Error())
	}
	return toolResult(out, false)
}

func toolFailure(message string) map[string]any {
	return toolResult(map[string]any{"error": message}, true)
}

func rpcEnvelope(id json.RawMessage, result any, rerr *rpcError) map[string]any {
	if rerr != nil {
		return map[string]any{"jsonrpc": "2.0", "id": id, "error": rerr}
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}
