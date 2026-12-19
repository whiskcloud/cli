package apitypes

import "time"

type AppLink struct {
	ID         string       `json:"id"`
	Caller     string       `json:"caller"`
	CallerID   string       `json:"caller_id"`
	Target     string       `json:"target"`
	TargetID   string       `json:"target_id"`
	State      AppLinkState `json:"state"`
	ProposedBy string       `json:"proposed_by,omitempty"`
	ApprovedBy string       `json:"approved_by,omitempty"`
	Reason     string       `json:"reason,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
	ApprovedAt *time.Time   `json:"approved_at,omitempty"`
}

type PutAppLinkRequest struct {
	Caller string `json:"caller"`
	Target string `json:"target"`
	Reason string `json:"reason,omitempty"`
}

type AppLinkState string

const (
	AppLinkProposed AppLinkState = "proposed"
	AppLinkApproved AppLinkState = "approved"
)

var (
	_ = more.addWire(AppLink{}, PutAppLinkRequest{})
	_ = more.addEnum(enumOf("AppLinkState", "APP_LINK_STATES", AppLinkProposed, AppLinkApproved))
)
