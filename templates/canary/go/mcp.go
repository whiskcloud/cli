//purity:shell

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

func mcpServer(store noteStore) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var in rpcRequest
		dec := json.NewDecoder(io.LimitReader(req.Body, mcpBodyLimit))
		err := dec.Decode(&in)
		if !understood(in, err) {
			rpcReply(w, nil, nil, &rpcError{Code: -32700, Message: "the body is not a JSON-RPC request"})
			return
		}
		if len(in.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result, rerr := mcpAnswer(req.Context(), store, identityFrom(req.Header), whiskHeaders(req.Header), in)
		rpcReply(w, in.ID, result, rerr)
	}
}

func mcpAnswer(ctx context.Context, store noteStore, id Identity, headers map[string]string, in rpcRequest) (any, *rpcError) {
	switch in.Method {
	case "tools/call":
		call, refused := toolCallFrom(in.Params)
		if refused != nil {
			return nil, refused
		}
		return mcpCall(ctx, store, id, headers, call.Name, call.Arguments.Body)
	}
	return mcpDescribe(in)
}

func mcpCall(ctx context.Context, store noteStore, id Identity, headers map[string]string, name, body string) (any, *rpcError) {
	switch name {
	case "list_notes":
		notes, err := store.ListNotes(ctx, callerOf(id))
		return toolAnswer(map[string]any{"notes": notes, "as": headers}, err), nil
	case "add_note":
		if no := posterRefusal(id); no != nil {
			return toolFailure(no.message), nil
		}
		text := strings.TrimSpace(body)
		if no := textRefusal(text); no != nil {
			return toolFailure(no.message), nil
		}
		note, err := store.InsertNote(ctx, callerOf(id), id.UserID, id.Email, text)
		return toolAnswer(note, err), nil
	}
	return nil, &rpcError{Code: -32602, Message: "no tool " + name}
}

func rpcReply(w http.ResponseWriter, id json.RawMessage, result any, rerr *rpcError) {
	writeJSON(w, http.StatusOK, rpcEnvelope(id, result, rerr))
}
