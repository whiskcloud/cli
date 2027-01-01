package apitypes

import (
	"time"

	"github.com/whisk-run/contract/connect"
)

type GrantKind string

const (
	GrantConnection GrantKind = "connection"
	GrantSecret     GrantKind = "secret"
	GrantAccess     GrantKind = "access"
	GrantData       GrantKind = "data"
)

type ConnectionEnvironment string

const (
	ConnectionProduction ConnectionEnvironment = "production"
	ConnectionPreviews   ConnectionEnvironment = "previews"
)

type ConnectionState string

const (
	ConnectionActive  ConnectionState = "active"
	ConnectionPaused  ConnectionState = "paused"
	ConnectionRevoked ConnectionState = "revoked"
)

type GrantNeeded struct {
	Kind          GrantKind             `json:"kind"`
	Name          string                `json:"name"`
	Environment   ConnectionEnvironment `json:"environment"`
	Hash          string                `json:"hash,omitempty"`
	RecipeChanged bool                  `json:"recipe_changed"`
	NewOperations []connect.Operation   `json:"new_operations"`
	Change        string                `json:"change,omitempty"`
	AI            *GrantAI              `json:"ai,omitempty"`
	SetBy         string                `json:"set_by,omitempty"`
	SetByName     string                `json:"set_by_name,omitempty"`
}

type GrantAI struct {
	SpendCap connect.SpendCap `json:"spend_cap"`
}

type ConnectionGrant struct {
	ID             string                `json:"id"`
	Environment    ConnectionEnvironment `json:"environment"`
	Hash           string                `json:"hash"`
	State          ConnectionState       `json:"state"`
	LimitPerMinute int                   `json:"limit_per_minute"`
	LimitPerDay    int                   `json:"limit_per_day"`
	GrantedBy      string                `json:"granted_by"`
	GrantedAt      time.Time             `json:"granted_at"`
	StateBy        string                `json:"state_by,omitempty"`
	StateAt        *time.Time            `json:"state_at,omitempty"`
	Current        bool                  `json:"current"`
	Missing        []connect.Operation   `json:"missing"`
	CallsToday     int                   `json:"calls_today"`
	RefusedToday   int                   `json:"refused_today"`
	SignIn         *ConnectionSignIn     `json:"sign_in,omitempty"`
}

type SignInState string

const (
	SignInNeeded SignInState = "needed"
	SignInActive SignInState = "active"
	SignInLapsed SignInState = "lapsed"
)

type ConnectionSignIn struct {
	State        SignInState `json:"state"`
	By           string      `json:"by,omitempty"`
	At           *time.Time  `json:"at,omitempty"`
	Scopes       []string    `json:"scopes"`
	LapsedAt     *time.Time  `json:"lapsed_at,omitempty"`
	LapsedReason string      `json:"lapsed_reason,omitempty"`
}

type SignInRequest struct {
	Environment ConnectionEnvironment `json:"environment"`
}

type SignInStart struct {
	URL string `json:"url"`
}

type Connection struct {
	Name        string              `json:"name"`
	Hash        string              `json:"hash"`
	Summary     connect.Summary     `json:"summary"`
	Unset       []string            `json:"unset"`
	Elsewhere   map[string][]string `json:"elsewhere,omitempty"`
	Grants      []ConnectionGrant   `json:"grants"`
	Waiting     bool                `json:"waiting"`
	Declined    bool                `json:"declined,omitempty"`
	Why         string              `json:"why,omitempty"`
	Keypair     *ConnectionKeypair  `json:"keypair,omitempty"`
	AI          *ConnectionAI       `json:"ai,omitempty"`
	RedirectURI string              `json:"redirect_uri,omitempty"`
	Proposed    bool                `json:"proposed,omitempty"`
}

type AIPeriod string

const (
	AIDay   AIPeriod = "day"
	AIWeek  AIPeriod = "week"
	AIMonth AIPeriod = "month"
	AITotal AIPeriod = "total"
)

type ConnectionAI struct {
	Windows    []AIWindow     `json:"windows"`
	Unreadable []AIUnreadable `json:"unreadable"`
}

type AIWindow struct {
	Period  AIPeriod   `json:"period"`
	Cap     float64    `json:"cap"`
	Spent   float64    `json:"spent"`
	Stopped bool       `json:"stopped"`
	Until   *time.Time `json:"until,omitempty"`
}

type AIUnreadable struct {
	DeployID  string    `json:"deploy_id"`
	Operation string    `json:"operation"`
	At        time.Time `json:"at"`
}

type ConnectionKeypair struct {
	Secret      string    `json:"secret"`
	Certificate string    `json:"certificate"`
	Fingerprint string    `json:"fingerprint"`
	MadeBy      string    `json:"made_by"`
	MadeAt      time.Time `json:"made_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type GrantConnectionRequest struct {
	Environment    ConnectionEnvironment `json:"environment"`
	Hash           string                `json:"spec_hash"`
	LimitPerMinute int                   `json:"limit_per_minute,omitempty"`
	LimitPerDay    int                   `json:"limit_per_day,omitempty"`
	SpendCap       *connect.SpendCap     `json:"spend_cap,omitempty"`
}

type DeclineConnectionRequest struct {
	Hash string `json:"spec_hash"`
}

type SpendCapRequest struct {
	Environment ConnectionEnvironment `json:"environment"`
	SpendCap    connect.SpendCap      `json:"spend_cap"`
}

type ConnectionLimitsRequest struct {
	Environment    ConnectionEnvironment `json:"environment"`
	LimitPerMinute int                   `json:"limit_per_minute,omitempty"`
	LimitPerDay    int                   `json:"limit_per_day,omitempty"`
}

type ConnectionStateRequest struct {
	Environment ConnectionEnvironment `json:"environment,omitempty"`
}

type BrokerDrop string

const (
	BrokerDropped     BrokerDrop = "dropped"
	BrokerUnreachable BrokerDrop = "unreachable"
)

type ProviderRevocation string

const (
	ProviderRevoked      ProviderRevocation = "revoked"
	ProviderFailed       ProviderRevocation = "failed"
	ProviderNotSupported ProviderRevocation = "not_supported"
	ProviderNoneHeld     ProviderRevocation = "none_held"
	ProviderUnknown      ProviderRevocation = "unknown"
)

type ConnectionsChanged struct {
	Changed  int                `json:"changed"`
	Broker   BrokerDrop         `json:"broker,omitempty"`
	Provider ProviderRevocation `json:"provider,omitempty"`
	Deleted  []string           `json:"deleted"`
}
