package apitypes

import (
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/status"
)

type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
}

type Org struct {
	ID          string         `json:"id"`
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Plan        string         `json:"plan"`
	PlanName    string         `json:"plan_name,omitempty"`
	Status      status.Org     `json:"status"`
	Region      string         `json:"region"`
	Role        Role           `json:"role,omitempty"`
	Kind        MemberKind     `json:"kind,omitempty"`
	ConfirmedAt *time.Time     `json:"confirmed_at,omitempty"`
	ExpiresAt   *time.Time     `json:"expires_at,omitempty"`
	Settings    map[string]any `json:"settings"`
	Limits      map[string]any `json:"limits"`
	CreatedAt   time.Time      `json:"created_at"`
	Timeline    Timeline       `json:"timeline"`
	DataKey     *bool          `json:"data_key,omitempty"`
	Comp        *Comp          `json:"comp,omitempty"`
	Support     *Support       `json:"support,omitempty"`
	UnderReview bool           `json:"under_review,omitempty"`
	WhiskOwn    bool           `json:"whisk_own,omitempty"`
}

type User struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	IsOperator bool   `json:"is_operator,omitempty"`
}

type Member struct {
	ID        string       `json:"id"`
	UserID    string       `json:"user_id"`
	Email     string       `json:"email"`
	Name      string       `json:"name"`
	Role      Role         `json:"role"`
	Kind      MemberKind   `json:"kind"`
	Status    MemberStatus `json:"status"`
	Groups    []string     `json:"groups"`
	InvitedBy string       `json:"invited_by,omitempty"`
	InviteURL string       `json:"invite_url,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
}

type Group struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Members   []string  `json:"members"`
	CreatedAt time.Time `json:"created_at"`
}

type App struct {
	ID                 string           `json:"id"`
	OrgID              string           `json:"org_id"`
	Slug               string           `json:"slug"`
	Name               string           `json:"name"`
	Hostname           string           `json:"hostname"`
	URL                string           `json:"url"`
	Region             string           `json:"region"`
	Status             status.App       `json:"status"`
	State              AppState         `json:"state"`
	AlwaysOn           bool             `json:"always_on"`
	ConventionsVersion int              `json:"conventions_version"`
	CurrentDeployID    string           `json:"current_deploy_id,omitempty"`
	GitURL             string           `json:"git_url"`
	NodeID             string           `json:"node_id,omitempty"`
	UnsetSecrets       []string         `json:"unset_secrets"`
	Memory             *AppMemory       `json:"memory,omitempty"`
	Start              *AppStart        `json:"start,omitempty"`
	LastDeployAt       *time.Time       `json:"last_deploy_at,omitempty"`
	Problem            *AppProblem      `json:"problem,omitempty"`
	Promoted           *AppPromoted     `json:"promoted,omitempty"`
	Boosted            *AppBoosted      `json:"boosted,omitempty"`
	Fork               *AppFork         `json:"fork,omitempty"`
	PausedAt           *time.Time       `json:"paused_at,omitempty"`
	NeedsUpgrade       *AppNeedsUpgrade `json:"needs_upgrade,omitempty"`
	Listing            *AppListing      `json:"listing,omitempty"`
	Access             *AppAccess       `json:"access,omitempty"`
	ShotAt             *time.Time       `json:"shot_at,omitempty"`
	Warnings           []Warning        `json:"warnings,omitempty"`
	CreatedAt          time.Time        `json:"created_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
}

type AppNeedsUpgrade struct {
	Since time.Time `json:"since"`
	Apps  int64     `json:"apps"`
}

type AppPromoted struct {
	Since     time.Time  `json:"since"`
	By        string     `json:"by"`
	InForce   bool       `json:"in_force"`
	PaidUntil *time.Time `json:"paid_until,omitempty"`
	EndsAt    *time.Time `json:"ends_at,omitempty"`
}

type AppBoosted struct {
	Since       time.Time  `json:"since"`
	By          string     `json:"by"`
	InForce     bool       `json:"in_force"`
	MemoryBytes int64      `json:"memory_bytes"`
	PaidUntil   *time.Time `json:"paid_until,omitempty"`
	EndsAt      *time.Time `json:"ends_at,omitempty"`
}

type AppProblem struct {
	Code     string    `json:"code"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
	ExitCode *int      `json:"exit_code,omitempty"`
	Log      []string  `json:"log,omitempty"`
}

type AppStart struct {
	TypicalMS int64 `json:"typical_ms"`
	Count     int   `json:"count"`
}

type AppMemory struct {
	LimitBytes        int64      `json:"limit_bytes"`
	UsedBytes         int64      `json:"used_bytes"`
	PeakBytes         int64      `json:"peak_bytes"`
	LastOutOfMemoryAt *time.Time `json:"last_out_of_memory_at,omitempty"`
}

type AppMemoryHistory struct {
	From        time.Time        `json:"from"`
	To          time.Time        `json:"to"`
	StepSeconds int              `json:"step_seconds"`
	LimitBytes  int64            `json:"limit_bytes"`
	Points      []AppMemoryPoint `json:"points"`
	Kills       []time.Time      `json:"kills"`
}

type AppMemoryPoint struct {
	At         time.Time `json:"at"`
	UsedBytes  int64     `json:"used_bytes"`
	LimitBytes int64     `json:"limit_bytes"`
}

type Environment struct {
	ID              string            `json:"id"`
	AppID           string            `json:"app_id"`
	Name            string            `json:"name"`
	Hostname        string            `json:"hostname"`
	URL             string            `json:"url"`
	HasDatabase     bool              `json:"has_database"`
	CurrentDeployID string            `json:"current_deploy_id,omitempty"`
	ExpiresAt       *time.Time        `json:"expires_at,omitempty"`
	Status          EnvironmentStatus `json:"status"`
	CreatedAt       time.Time         `json:"created_at"`
}

type Build struct {
	ID            string          `json:"id"`
	AppID         string          `json:"app_id"`
	EnvironmentID string          `json:"environment_id"`
	CommitSHA     string          `json:"commit_sha"`
	Branch        string          `json:"branch"`
	Message       string          `json:"message"`
	Changes       []string        `json:"changes"`
	Status        status.Build    `json:"status"`
	Builder       string          `json:"builder"`
	ImageDigest   string          `json:"image_digest,omitempty"`
	ImageFrom     string          `json:"image_from,omitempty"`
	StartedAt     *time.Time      `json:"started_at,omitempty"`
	FinishedAt    *time.Time      `json:"finished_at,omitempty"`
	Error         *werrors.Detail `json:"error,omitempty"`
	TriggeredBy   string          `json:"triggered_by"`
	CreatedAt     time.Time       `json:"created_at"`
}

type Phase struct {
	Phase  string    `json:"phase"`
	At     time.Time `json:"at"`
	Detail string    `json:"detail,omitempty"`
}

type Deploy struct {
	ID               string          `json:"id"`
	AppID            string          `json:"app_id"`
	EnvironmentID    string          `json:"environment_id"`
	Environment      string          `json:"environment"`
	BuildID          string          `json:"build_id"`
	CommitSHA        string          `json:"commit_sha"`
	Branch           string          `json:"branch"`
	Message          string          `json:"message"`
	Changes          []string        `json:"changes"`
	SecurityUpdate   bool            `json:"security_update,omitempty"`
	Status           status.Deploy   `json:"status"`
	Phases           []Phase         `json:"phases"`
	Error            *werrors.Detail `json:"error,omitempty"`
	NodeID           string          `json:"node_id,omitempty"`
	PreviousDeployID string          `json:"previous_deploy_id,omitempty"`
	TriggeredBy      string          `json:"triggered_by"`
	TriggeredByLabel string          `json:"triggered_by_label"`
	AppName          string          `json:"app_name,omitempty"`
	AppSlug          string          `json:"app_slug,omitempty"`
	OrgSlug          string          `json:"org_slug,omitempty"`
	OrgName          string          `json:"org_name,omitempty"`
	StartMS          *int64          `json:"start_ms,omitempty"`
	Warnings         []Warning       `json:"warnings"`
	GrantsNeeded     []GrantNeeded   `json:"grants_needed"`
	Rehearsal        *Rehearsal      `json:"rehearsal,omitempty"`
	Data             *DataRollback   `json:"data,omitempty"`
	Hold             *UpdateHold     `json:"hold,omitempty"`
	Unit             *DeployUnit     `json:"unit,omitempty"`
	StartedAt        *time.Time      `json:"started_at,omitempty"`
	FinishedAt       *time.Time      `json:"finished_at,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
}

type DeployEvent struct {
	DeployID string          `json:"deploy_id"`
	Status   status.Deploy   `json:"status"`
	Seq      int             `json:"seq"`
	Phase    Phase           `json:"phase"`
	Error    *werrors.Detail `json:"error,omitempty"`
	Done     bool            `json:"done"`
	URL      string          `json:"url,omitempty"`
	Unset    []string        `json:"unset_secrets,omitempty"`
	StartMS  *int64          `json:"start_ms,omitempty"`
	Warnings []Warning       `json:"warnings,omitempty"`
}

type Secret struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Scope        SecretScope `json:"scope"`
	AppID        string      `json:"app_id,omitempty"`
	Set          bool        `json:"set"`
	Version      int         `json:"version"`
	Managed      bool        `json:"managed"`
	Previews     bool        `json:"previews"`
	SetBy        string      `json:"set_by,omitempty"`
	SetByName    string      `json:"set_by_name,omitempty"`
	SetAt        *time.Time  `json:"set_at,omitempty"`
	LastReadAt   *time.Time  `json:"last_read_at,omitempty"`
	Consumers    []string    `json:"consumers"`
	Apps         []string    `json:"apps"`
	HeldAt       *time.Time  `json:"held_at,omitempty"`
	HeldProvider string      `json:"held_provider,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
}

type SecretVersion struct {
	Version       int       `json:"version"`
	Length        int       `json:"length"`
	CreatedBy     string    `json:"created_by"`
	CreatedByName string    `json:"created_by_name,omitempty"`
	Note          string    `json:"note,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type SecretRead struct {
	Version    int          `json:"version"`
	ReadByKind SecretReader `json:"read_by_kind"`
	ReadByID   string       `json:"read_by_id"`
	ReadAt     time.Time    `json:"read_at"`
}

type Grant struct {
	SubjectKind SubjectKind `json:"subject_kind"`
	SubjectID   string      `json:"subject_id,omitempty"`
	Audience    Audience    `json:"audience"`
	Label       string      `json:"label,omitempty"`
}

type Access struct {
	AppID    string    `json:"app_id"`
	Grants   []Grant   `json:"grants"`
	Openings []Opening `json:"openings"`
}

type Opening struct {
	Kind      OpeningKind `json:"kind"`
	Path      string      `json:"path,omitempty"`
	Name      string      `json:"name,omitempty"`
	Who       OpeningWho  `json:"who"`
	Challenge bool        `json:"challenge,omitempty"`
}

type Domain struct {
	ID          string        `json:"id"`
	Hostname    string        `json:"hostname"`
	Kind        DomainKind    `json:"kind"`
	Verified    bool          `json:"verified"`
	CertStatus  CertStatus    `json:"cert_status"`
	CDN         bool          `json:"cdn"`
	RedirectTo  string        `json:"redirect_to,omitempty"`
	Main        bool          `json:"main,omitempty"`
	TXTRecord   string        `json:"txt_record,omitempty"`
	TXTValue    string        `json:"txt_value,omitempty"`
	CNAMETarget string        `json:"cname_target,omitempty"`
	Addresses   []string      `json:"addresses,omitempty"`
	ApexTarget  string        `json:"apex_target,omitempty"`
	Records     []DNSRecord   `json:"records,omitempty"`
	Status      DomainStatus  `json:"status"`
	AddedBy     DomainAddedBy `json:"added_by,omitempty"`
	CertError   string        `json:"cert_error,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
}

type Token struct {
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	Label      string            `json:"label"`
	Scopes     []string          `json:"scopes"`
	AppID      string            `json:"app_id,omitempty"`
	OnBehalfOf string            `json:"on_behalf_of,omitempty"`
	Bound      bool              `json:"bound"`
	DeviceName string            `json:"device_name,omitempty"`
	ExpiresAt  *time.Time        `json:"expires_at,omitempty"`
	LastUsedAt *time.Time        `json:"last_used_at,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	Names      map[string]string `json:"names,omitempty"`
}

type Session struct {
	ID             string       `json:"id"`
	Current        bool         `json:"current"`
	Method         SignInMethod `json:"method"`
	IP             string       `json:"ip"`
	UserAgent      string       `json:"user_agent"`
	LastSeenAt     time.Time    `json:"last_seen_at"`
	CreatedAt      time.Time    `json:"created_at"`
	ExpiresAt      time.Time    `json:"expires_at"`
	ConfirmedUntil *time.Time   `json:"confirmed_until,omitempty"`
}

type Whoami struct {
	User       User            `json:"user"`
	Orgs       []Org           `json:"orgs"`
	Token      *WhoamiToken    `json:"token,omitempty"`
	Session    *Session        `json:"session,omitempty"`
	Identity   *WhoamiIdentity `json:"identity,omitempty"`
	NotInLogin []NotInLogin    `json:"not_in_login,omitempty"`
	Flags      []string        `json:"flags,omitempty"`
	LastOrg    string          `json:"last_org,omitempty"`
	Showcase   *WhoamiShowcase `json:"showcase,omitempty"`
}

type WhoamiShowcase struct {
	Org       string `json:"org"`
	Name      string `json:"name"`
	LeaveURL  string `json:"leave_url"`
	StartURL  string `json:"start_url"`
	Alongside bool   `json:"alongside,omitempty"`
	Business  *Org   `json:"business,omitempty"`
}

type NotInLogin struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	Fix  string `json:"fix"`
}

type WhoamiIdentity struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Categories []string `json:"categories"`
}

type AuditEvent struct {
	ID         string    `json:"id"`
	ActorKind  ActorKind `json:"actor_kind"`
	ActorID    string    `json:"actor_id"`
	ActorLabel string    `json:"actor_label"`
	OnBehalfOf string    `json:"on_behalf_of,omitempty"`
	Action     string    `json:"action"`
	TargetKind string    `json:"target_kind"`
	TargetID   string    `json:"target_id"`
	Before     any       `json:"before,omitempty"`
	After      any       `json:"after,omitempty"`
	IP         string    `json:"ip,omitempty"`
	At         time.Time `json:"at"`
}

type Manifest struct {
	CommitSHA string           `json:"commit_sha"`
	Valid     bool             `json:"valid"`
	Content   map[string]any   `json:"content"`
	Errors    []map[string]any `json:"errors"`
	CreatedAt time.Time        `json:"created_at"`
}

func NewValidation() Validation {
	return Validation{Limits: struct {
		RepoBytes int64 `json:"repo_bytes"`
	}{RepoBytes: 1 << 50}}
}

type Validation struct {
	Valid    bool `json:"valid"`
	Problems []struct {
		Path    string `json:"path"`
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"problems"`
	Plan   string `json:"plan"`
	Limits struct {
		RepoBytes int64 `json:"repo_bytes"`
	} `json:"limits"`
	Unavailable []string           `json:"unavailable"`
	Start       *AppStart          `json:"start,omitempty"`
	Promoted    bool               `json:"promoted"`
	Calls       CallConsent        `json:"calls"`
	Listing     *ValidationListing `json:"listing,omitempty"`
	Names       []string           `json:"names,omitempty"`
	MemoryBytes int64              `json:"memory_bytes,omitempty"`
}

type CallConsent struct {
	NotAccepted []string `json:"not_accepted"`
	Unlisted    []string `json:"unlisted"`
}

type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
}

type DeviceToken struct {
	Status    DeviceStatus `json:"status"`
	Token     string       `json:"token,omitempty"`
	ExpiresAt *time.Time   `json:"expires_at,omitempty"`
	Scopes    []string     `json:"scopes,omitempty"`
	Org       *Org         `json:"org,omitempty"`
	User      *User        `json:"user,omitempty"`
	Orgs      []Org        `json:"orgs,omitempty"`
}

type DeviceInfo struct {
	UserCode      string           `json:"user_code"`
	Status        DeviceStatus     `json:"status"`
	ExpiresAt     time.Time        `json:"expires_at"`
	Orgs          []Org            `json:"orgs"`
	RequestedFrom RequestedFrom    `json:"requested_from"`
	Suggested     DeviceSuggestion `json:"suggested"`
}

type RequestedFrom struct {
	Agent      string `json:"agent"`
	DeviceName string `json:"device_name"`
	OS         string `json:"os"`
	IP         string `json:"ip"`
	Country    string `json:"country"`
	Network    string `json:"network"`
}

type DeviceCodeRequest struct {
	PublicKey  string `json:"public_key"`
	Agent      string `json:"agent,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	OS         string `json:"os,omitempty"`
	Org        string `json:"org,omitempty"`
	App        string `json:"app,omitempty"`
}

type WhoamiToken struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Label      string    `json:"label"`
	Scopes     []string  `json:"scopes"`
	ExpiresAt  time.Time `json:"expires_at"`
	Bound      bool      `json:"bound"`
	DeviceName string    `json:"device_name,omitempty"`
}

type GitPassword struct {
	Username  string    `json:"username"`
	Password  string    `json:"password"`
	ExpiresAt time.Time `json:"expires_at"`
}

type TokenRenewal struct {
	ExpiresAt time.Time `json:"expires_at"`
}

type CreateOrgRequest struct {
	Name   string `json:"name"`
	Slug   string `json:"slug,omitempty"`
	Region string `json:"region,omitempty"`
}

type PatchOrgRequest struct {
	Name *string `json:"name,omitempty"`
}

type ConfirmOrgRequest struct {
	Name   string `json:"name"`
	Email  string `json:"email"`
	Region string `json:"region,omitempty"`
}

type InviteRequest struct {
	Email string     `json:"email"`
	Name  string     `json:"name,omitempty"`
	Role  Role       `json:"role"`
	Kind  MemberKind `json:"kind,omitempty"`
	Apps  []string   `json:"apps,omitempty"`
}

type PersonAppsRequest struct {
	Apps []string `json:"apps"`
}

type PatchMemberRequest struct {
	Role Role       `json:"role,omitempty"`
	Kind MemberKind `json:"kind,omitempty"`
}

type GroupRequest struct {
	Name string `json:"name"`
}

type GroupMembersRequest struct {
	Members []string `json:"members"`
}

type CreateAppRequest struct {
	Slug   string `json:"slug"`
	Name   string `json:"name,omitempty"`
	Region string `json:"region,omitempty"`
}

type RenameAppRequest struct {
	Slug string `json:"slug"`
}

type AlwaysOnRequest struct {
	AlwaysOn bool `json:"always_on"`
}

type AlwaysOnResult struct {
	Commit   string `json:"commit"`
	Changed  bool   `json:"changed"`
	DeployID string `json:"deploy_id,omitempty"`
}

type PatchAppRequest struct {
	Name     *string        `json:"name,omitempty"`
	AlwaysOn *bool          `json:"always_on,omitempty"`
	Settings map[string]any `json:"settings,omitempty"`
}

type ValidateRequest struct {
	Manifest string `json:"manifest"`
}

type AccessRequest struct {
	Grants []Grant `json:"grants,omitempty"`
	Add    []Grant `json:"add,omitempty"`
	Remove []Grant `json:"remove,omitempty"`
}

type CreateDeployRequest struct {
	BuildID     string `json:"build_id,omitempty"`
	DeployID    string `json:"deploy_id,omitempty"`
	CommitSHA   string `json:"commit_sha,omitempty"`
	Environment string `json:"environment,omitempty"`
	Rebuild     bool   `json:"rebuild,omitempty"`
}

type DeclareSecretRequest struct {
	Name  string      `json:"name"`
	Scope SecretScope `json:"scope,omitempty"`
	AppID string      `json:"app_id,omitempty"`
	Value string      `json:"value,omitempty"`
}

type SecretValueRequest struct {
	Value string `json:"value"`
	AppID string `json:"app_id,omitempty"`
	Note  string `json:"note,omitempty"`
}

type RollbackSecretRequest struct {
	Version int    `json:"version"`
	AppID   string `json:"app_id,omitempty"`
}

type ShareSecretRequest struct {
	AppID string `json:"app_id"`
}

type SharedSecret struct {
	Secret Secret   `json:"secret"`
	Apps   []string `json:"apps"`
}

type DomainRequest struct {
	Hostname string `json:"hostname"`
}

type DeployKeyResponse struct {
	Token  Token  `json:"token"`
	Value  string `json:"value"`
	GitURL string `json:"git_url"`
}

type DeviceApproveRequest struct {
	UserCode string        `json:"user_code"`
	Agent    string        `json:"agent,omitempty"`
	Access   AccessChoice  `json:"access"`
	Deny     bool          `json:"deny,omitempty"`
	AllOrgs  bool          `json:"all_orgs,omitempty"`
	OrgID    string        `json:"org_id,omitempty"`
	AppID    string        `json:"app_id,omitempty"`
	NewOrg   *NewAccessOrg `json:"new_org,omitempty"`
}

type OrgHome struct {
	Org        Org      `json:"org"`
	Apps       []App    `json:"apps"`
	Running    int      `json:"running"`
	Sleeping   int      `json:"sleeping"`
	Problems   int      `json:"problems"`
	NeedsYou   NeedsYou `json:"needs_you"`
	TrustLine  string   `json:"trust_line"`
	Owners     []string `json:"owners"`
	Categories []string `json:"categories"`
}

type HomeCounts struct {
	Apps      int `json:"apps"`
	Approvals int `json:"approvals"`
}

type NeedsYou struct {
	UnsetSecrets   []string `json:"unset_secrets"`
	PendingInvites int      `json:"pending_invites"`
	FailedDeploys  int      `json:"failed_deploys"`
	Approvals      int      `json:"approvals"`
	Confirm        bool     `json:"confirm"`
	FailingLogs    []string `json:"failing_logs"`
	Grants         []string `json:"grants"`
}

type Comp struct {
	Plan     string     `json:"plan"`
	EndsAt   *time.Time `json:"ends_at"`
	Reason   string     `json:"reason"`
	By       string     `json:"by"`
	CompedAt time.Time  `json:"comped_at"`
}

type Timeline struct {
	Status       status.Org   `json:"status"`
	PastDueAt    *time.Time   `json:"past_due_at,omitempty"`
	StopsAt      *time.Time   `json:"stops_at,omitempty"`
	FrozenAt     *time.Time   `json:"frozen_at,omitempty"`
	FrozenReason FrozenReason `json:"frozen_reason,omitempty"`
	ShreddingAt  *time.Time   `json:"shredding_at,omitempty"`
	ShreddedAt   *time.Time   `json:"shredded_at,omitempty"`
	ShreddingFor ShreddingFor `json:"shredding_for,omitempty"`
	Restorable   bool         `json:"restorable,omitempty"`
}

type Support struct {
	ID        string     `json:"id"`
	Org       string     `json:"org"`
	Reason    string     `json:"reason"`
	StartedAt time.Time  `json:"started_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

type Warning struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fix     string         `json:"fix"`
	Details map[string]any `json:"details,omitempty"`
}
