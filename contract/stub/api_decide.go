package stub

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/over"
)

func hasName(req enqueueRequest) bool { return req.Name != "" }

func enqueueInvalidBody() werrors.Body {
	return werrors.New("INVALID_REQUEST", "The event needs a name.", `Send {"name": "<event name>", "data": {...}} with an optional dedupe_key.`, map[string]any{"problems": []map[string]string{{"path": "/name", "message": "required"}}})
}

func dataOrEmpty(data json.RawMessage) json.RawMessage {
	if data == nil {
		return json.RawMessage("{}")
	}
	return data
}

func engineRefusedBody(err error) werrors.Body {
	return werrors.New("PLATFORM_UNAVAILABLE", "The workflow engine did not accept the event: "+err.Error(), "Check that the Inngest dev server is running (the stub starts it unless --no-inngest was given).", nil)
}

func inngestEvent(name string, data json.RawMessage, dedupe string, at time.Time) map[string]any {
	if dedupe == "" {
		return map[string]any{"name": name, "data": data, "ts": at.UnixMilli()}
	}
	return map[string]any{"name": name, "data": data, "ts": at.UnixMilli(), "id": dedupe}
}

func eventIDFrom(status int, raw []byte, dedupe string) (string, error) {
	if status/100 != 2 {
		return "", fmt.Errorf("status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var out struct {
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.IDs) > 0 {
		return out.IDs[0], nil
	}
	return dedupe, nil
}

func validDecision(decision string) bool { return decision == "approved" || decision == "rejected" }

func decisionInvalidBody() werrors.Body {
	return werrors.New("INVALID_REQUEST", "decision must be approved or rejected.", `Send {"decision": "approved" | "rejected", "note": "optional"}.`, nil)
}

func approvalMissingBody(id, apiURL, org, app string) werrors.Body {
	return werrors.New("NOT_FOUND", "No approval "+id+" is waiting.", "List approvals with GET "+apiURL+"/v1/orgs/"+org+"/apps/"+app+"/approvals.", nil)
}

func approvalDecidedBody(id, status string) werrors.Body {
	return werrors.New("INVALID_REQUEST", "Approval "+id+" was already decided: "+status+".", "Each approval is decided once.", nil)
}

func decisionRefusedBody(err error) werrors.Body {
	return werrors.New("PLATFORM_UNAVAILABLE", "The decision could not reach the workflow engine: "+err.Error(), "Check the Inngest dev server and retry.", nil)
}

func actorOf(id *identity) map[string]any {
	if id == nil {
		return map[string]any{"user_id": "", "email": "", "name": ""}
	}
	return map[string]any{"user_id": id.UserID, "email": id.Email, "name": id.Name}
}

func decisionRecord(id, decision string, actor map[string]any, at time.Time, note string) map[string]any {
	return map[string]any{"approval_id": id, "decision": decision, "actor": actor, "at": at.UTC().Format(time.RFC3339), "note": note}
}

func eventsIn(body []byte) []map[string]any {
	var many []map[string]any
	if json.Unmarshal(body, &many) == nil {
		return many
	}
	var one map[string]any
	if json.Unmarshal(body, &one) == nil {
		return []map[string]any{one}
	}
	return []map[string]any{}
}

func requestedApprovals(body []byte, at time.Time) []approval {
	requests := over.Keep(eventsIn(body), func(evt map[string]any) bool {
		return evt["name"] == approvalRequested && approvalID(evt) != ""
	})
	return over.Map(requests, func(evt map[string]any) approval { return pendingApproval(evt, at) })
}

func eventData(evt map[string]any) map[string]any {
	data, _ := evt["data"].(map[string]any)
	return data
}

func textField(data map[string]any, name string) string {
	text, _ := data[name].(string)
	return text
}

func approvalID(evt map[string]any) string { return textField(eventData(evt), "approval_id") }

func pendingApproval(evt map[string]any, at time.Time) approval {
	data := eventData(evt)
	return approval{ID: approvalID(evt), To: textField(data, "to"), Title: textField(data, "title"), Data: data["data"],
		Function: textField(data, "function"), RunID: textField(data, "run_id"), RequestedAt: at, Status: "pending"}
}

func approvalLine(ap approval, apiURL string) string {
	return fmt.Sprintf("approval requested: %s (%s) for %s; decide with: curl -X POST %s/approvals/%s -d '{\"decision\":\"approved\"}'", ap.ID, ap.Title, ap.To, apiURL, ap.ID)
}

var errNoEngine = errors.New("no workflow engine configured")
