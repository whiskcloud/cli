package api

import (
	"encoding/json"

	"github.com/whisk-run/contract/apitypes"
)

type DBURL = apitypes.DatabaseURL

func PrivateURL(u DBURL) bool { return u.Reachable == "platform" }

type Snapshot = apitypes.DatabaseSnapshot

type Restore = apitypes.RestoreJSON

func RestoreError(r Restore) *ErrorBody {
	if len(r.Error) == 0 || string(r.Error) == "null" {
		return nil
	}
	var e ErrorBody
	if json.Unmarshal(r.Error, &e) != nil {
		return &ErrorBody{Code: "RESTORE_FAILED", Message: "The restore recorded an error the CLI cannot read."}
	}
	return &e
}

type ErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fix     string         `json:"fix"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *ErrorBody) UnmarshalJSON(b []byte) error {
	type bare ErrorBody
	var wrapped struct {
		Error *bare `json:"error"`
	}
	if err := json.Unmarshal(b, &wrapped); err == nil && wrapped.Error != nil {
		*e = ErrorBody(*wrapped.Error)
		return nil
	}
	return json.Unmarshal(b, (*bare)(e))
}

type QueryResult = apitypes.DatabaseQueryResult

type QueryRequest = apitypes.DbQueryRequest

type DBSchema = apitypes.DatabaseSchema

type DBTable = apitypes.DatabaseTable

type FilesRestored = apitypes.FilesRestored
