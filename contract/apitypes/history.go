package apitypes

import (
	"encoding/json"
)

type AppHistoryChange struct {
	Cursor  string          `json:"cursor"`
	At      string          `json:"at"`
	Op      string          `json:"op"`
	Table   string          `json:"table"`
	Key     json.RawMessage `json:"key,omitempty"`
	Was     json.RawMessage `json:"was,omitempty"`
	Before  json.RawMessage `json:"before,omitempty"`
	After   json.RawMessage `json:"after,omitempty"`
	Who     string          `json:"who,omitempty"`
	Agent   string          `json:"agent,omitempty"`
	Request string          `json:"request,omitempty"`
}

type AppHistory struct {
	Changes   []AppHistoryChange `json:"changes"`
	Next      string             `json:"next"`
	Capturing bool               `json:"capturing"`
}

var _ = more.addWire(AppHistoryChange{}, AppHistory{})
