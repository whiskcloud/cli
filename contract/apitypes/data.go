package apitypes

import (
	"time"
)

type EmailProvider string

const (
	EmailPlatform EmailProvider = "platform"
	EmailSMTP     EmailProvider = "smtp"
)

type EmailDomainStatus string

const (
	EmailDomainPending  EmailDomainStatus = "pending"
	EmailDomainVerified EmailDomainStatus = "verified"
	EmailDomainPaused   EmailDomainStatus = "paused"
)

type EmailAttachment struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type,omitempty"`
	Content     string `json:"content,omitempty"`
	StorageKey  string `json:"storage_key,omitempty"`
	ContentID   string `json:"content_id,omitempty"`
}

type EmailDomain struct {
	ID            string            `json:"id"`
	Domain        string            `json:"domain"`
	App           string            `json:"app,omitempty"`
	DefaultFrom   string            `json:"default_from,omitempty"`
	Status        EmailDomainStatus `json:"status"`
	DNSRecords    []DNSRecord       `json:"dns_records"`
	BounceRate    float64           `json:"bounce_rate"`
	ComplaintRate float64           `json:"complaint_rate"`
	VerifiedAt    time.Time         `json:"verified_at,omitzero"`
	CheckedAt     time.Time         `json:"checked_at,omitzero"`
	CreatedAt     time.Time         `json:"created_at"`
}

type PatchEmailDomainRequest struct {
	App         *string `json:"app,omitempty"`
	DefaultFrom *string `json:"default_from,omitempty"`
}

type EmailStatus struct {
	Provider        EmailProvider `json:"provider"`
	Domains         []EmailDomain `json:"domains"`
	SentToday       int64         `json:"sent_today"`
	DailyLimit      int64         `json:"daily_limit"`
	MonthlyLimit    int64         `json:"monthly_limit"`
	SentMonth       int64         `json:"sent_month"`
	BilledPastDaily bool          `json:"billed_past_daily"`
	SharedFrom      string        `json:"shared_from"`
}

type EmailProviderRequest struct {
	Kind EmailProvider `json:"kind"`
}

type EmailProviderSet struct {
	Provider EmailProvider `json:"provider"`
	Org      string        `json:"org"`
}

type EmailSendStatus string

const (
	EmailSendSent       EmailSendStatus = "sent"
	EmailSendDelayed    EmailSendStatus = "delayed"
	EmailSendDelivered  EmailSendStatus = "delivered"
	EmailSendFailed     EmailSendStatus = "failed"
	EmailSendBounced    EmailSendStatus = "bounced"
	EmailSendComplained EmailSendStatus = "complained"
)

type EmailSend struct {
	ID        string           `json:"id"`
	Status    EmailSendStatus  `json:"status"`
	Detail    string           `json:"detail"`
	UpdatedAt time.Time        `json:"updated_at"`
	Events    []EmailSendEvent `json:"events"`
}

type EmailSendEvent struct {
	Status EmailSendStatus `json:"status"`
	At     time.Time       `json:"at"`
}

type BucketProvider string

const (
	BucketPlatform BucketProvider = "whisk"
	BucketBYO      BucketProvider = "byo"
)

type StorageInfo struct {
	Provider          BucketProvider `json:"provider"`
	Endpoint          string         `json:"endpoint"`
	Region            string         `json:"region"`
	Bucket            string         `json:"bucket"`
	UsedBytes         int64          `json:"used_bytes"`
	LimitBytes        int64          `json:"limit_bytes"`
	OwnBucketIncluded bool           `json:"own_bucket_included"`
	FilesMeasuredAt   *time.Time     `json:"files_measured_at,omitempty"`
}

type StorageProviderRequest struct {
	Kind      BucketProvider `json:"kind"`
	Endpoint  string         `json:"endpoint"`
	Region    string         `json:"region"`
	Bucket    string         `json:"bucket"`
	AccessKey string         `json:"access_key"`
	SecretKey string         `json:"secret_key"`
}

type StorageProviderSet struct {
	Provider BucketProvider `json:"provider"`
	Endpoint string         `json:"endpoint"`
	Region   string         `json:"region"`
	Bucket   string         `json:"bucket"`
}

type AppStorage struct {
	DatabaseBytes   int64      `json:"database_bytes"`
	HistoryBytes    int64      `json:"history_bytes"`
	FilesBytes      int64      `json:"files_bytes"`
	RepoBytes       int64      `json:"repo_bytes"`
	UsedBytes       int64      `json:"used_bytes"`
	OrgUsedBytes    int64      `json:"org_used_bytes"`
	LimitBytes      int64      `json:"limit_bytes"`
	FilesMeasuredAt *time.Time `json:"files_measured_at,omitempty"`
}

type UploadStatus string

const (
	UploadAuthorised UploadStatus = "authorised"
	UploadClean      UploadStatus = "clean"
	UploadInfected   UploadStatus = "infected"
	UploadUnscanned  UploadStatus = "unscanned"
	UploadMissing    UploadStatus = "missing"
)

type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityPublic  Visibility = "public"
)

type Upload struct {
	ID           string       `json:"id"`
	Key          string       `json:"key"`
	Filename     string       `json:"filename"`
	Bytes        int64        `json:"bytes"`
	ContentType  string       `json:"content_type"`
	Status       UploadStatus `json:"status"`
	Detail       string       `json:"detail,omitempty"`
	AuthorisedBy string       `json:"authorised_by"`
	AuthorisedAt time.Time    `json:"authorised_at"`
	ScannedAt    time.Time    `json:"scanned_at,omitzero"`
	Visibility   Visibility   `json:"visibility"`
	Media        *UploadMedia `json:"media,omitempty"`
	Image        *UploadImage `json:"image,omitempty"`
	URL          string       `json:"url,omitempty"`
	FilePath     string       `json:"file_path"`
	FileURL      string       `json:"file_url,omitempty"`
	Canonical    string       `json:"canonical,omitempty"`
	Path         string       `json:"path,omitempty"`
}

type MediaStatus string

const (
	MediaPending    MediaStatus = "pending"
	MediaConverting MediaStatus = "converting"
	MediaReady      MediaStatus = "ready"
	MediaFailed     MediaStatus = "failed"
	MediaHeld       MediaStatus = "held"
)

type MediaKind string

const (
	MediaVideo MediaKind = "video"
	MediaAudio MediaKind = "audio"
)

type UploadMedia struct {
	Status     MediaStatus `json:"status"`
	Detail     string      `json:"detail,omitempty"`
	Kind       MediaKind   `json:"kind"`
	DurationMS int64       `json:"duration_ms,omitempty"`
	Width      int         `json:"width,omitempty"`
	Height     int         `json:"height,omitempty"`
	Outputs    []string    `json:"outputs"`
	Path       string      `json:"path"`
	URL        string      `json:"url,omitempty"`
	EmbedURL   string      `json:"embed_url,omitempty"`
	HTML       string      `json:"html"`
}

type UploadImage struct {
	Path   string `json:"path"`
	URL    string `json:"url,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type MediaLink struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	URL  string `json:"url,omitempty"`
}

type MediaLinks struct {
	ExpiresAt time.Time   `json:"expires_at"`
	Links     []MediaLink `json:"links"`
}

type MediaLinkKey struct {
	Generation    int       `json:"generation"`
	RotatedAt     time.Time `json:"rotated_at"`
	PreviousUntil time.Time `json:"previous_until"`
}

type PackageSeverity string

const (
	SeverityCritical PackageSeverity = "critical"
	SeverityHigh     PackageSeverity = "high"
	SeverityMedium   PackageSeverity = "medium"
	SeverityLow      PackageSeverity = "low"
	SeverityUnknown  PackageSeverity = "unknown"
)

type PackageWhere string

const (
	FoundInImage  PackageWhere = "image"
	FoundInSource PackageWhere = "source"
)

type PackageReach string

const (
	ReachCalled    PackageReach = "called"
	ReachNotCalled PackageReach = "not_called"
	ReachUnknown   PackageReach = "unknown"
)

func (r PackageReach) NotCalled() bool { return r == ReachNotCalled }

type PackageFinding struct {
	ID        string          `json:"id"`
	Aliases   []string        `json:"aliases,omitempty"`
	Package   string          `json:"package"`
	Ecosystem string          `json:"ecosystem,omitempty"`
	Version   string          `json:"version"`
	Fixed     string          `json:"fixed,omitempty"`
	Severity  PackageSeverity `json:"severity"`
	Title     string          `json:"title,omitempty"`
	URL       string          `json:"url,omitempty"`
	Where     PackageWhere    `json:"where"`
	Path      string          `json:"path,omitempty"`
	Tool      string          `json:"tool"`
	Reach     PackageReach    `json:"reach"`
}

type PackageCounts struct {
	Critical  int `json:"critical"`
	High      int `json:"high"`
	Medium    int `json:"medium"`
	Low       int `json:"low"`
	Unknown   int `json:"unknown"`
	Fixable   int `json:"fixable"`
	Attention int `json:"attention"`
	NotCalled int `json:"not_called"`
}

func (c PackageCounts) Total() int { return c.Critical + c.High + c.Medium + c.Low + c.Unknown }

type ScanStatus string

const (
	ScanQueued  ScanStatus = "queued"
	ScanRunning ScanStatus = "running"
	ScanDone    ScanStatus = "done"
	ScanFailed  ScanStatus = "failed"
	ScanSkipped ScanStatus = "skipped"
)

type ScanTrigger string

const (
	ScanOnDeploy  ScanTrigger = "deploy"
	ScanDaily     ScanTrigger = "daily"
	ScanOnRequest ScanTrigger = "request"
)

type PackageScan struct {
	ID          string           `json:"id"`
	Status      ScanStatus       `json:"status"`
	Trigger     ScanTrigger      `json:"trigger"`
	BuildID     string           `json:"build_id,omitempty"`
	CommitSHA   string           `json:"commit_sha,omitempty"`
	ImageDigest string           `json:"image_digest,omitempty"`
	Error       string           `json:"error,omitempty"`
	Counts      PackageCounts    `json:"counts"`
	Findings    []PackageFinding `json:"findings,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
	StartedAt   time.Time        `json:"started_at,omitzero"`
	FinishedAt  time.Time        `json:"finished_at,omitzero"`
}

type Packages struct {
	Included bool         `json:"included"`
	Scan     *PackageScan `json:"scan"`
	Pending  *PackageScan `json:"pending,omitempty"`
	Fix      *SecurityFix `json:"fix,omitempty"`
}

type SecurityFix struct {
	BuildID  string           `json:"build_id"`
	DeployID string           `json:"deploy_id"`
	Fixes    []PackageFinding `json:"fixes"`
	BuiltAt  time.Time        `json:"built_at"`
}

func (f PackageFinding) Serious() bool {
	return (f.Severity == SeverityCritical || f.Severity == SeverityHigh) && f.Fixed != "" && !f.Reach.NotCalled()
}

type OrgPackages struct {
	Included bool          `json:"included"`
	Apps     []AppPackages `json:"apps"`
}

type AppPackages struct {
	App  string      `json:"app"`
	Name string      `json:"name"`
	Scan PackageScan `json:"scan"`
}

type LogDestinationKind string

const (
	LogToHTTPS   LogDestinationKind = "https"
	LogToDatadog LogDestinationKind = "datadog"
	LogToOTLP    LogDestinationKind = "otlp"
)

type LogDestinationStatus string

const (
	LogSending LogDestinationStatus = "sending"
	LogWaiting LogDestinationStatus = "waiting"
	LogFailing LogDestinationStatus = "failing"
	LogStopped LogDestinationStatus = "stopped"
)

type LogDestination struct {
	ID           string               `json:"id"`
	Kind         LogDestinationKind   `json:"kind"`
	URL          string               `json:"url,omitempty"`
	Site         string               `json:"site,omitempty"`
	Where        string               `json:"where"`
	Headers      []string             `json:"headers"`
	Status       LogDestinationStatus `json:"status"`
	LinesSent    int64                `json:"lines_sent"`
	LastSentAt   time.Time            `json:"last_sent_at,omitzero"`
	FailingSince time.Time            `json:"failing_since,omitzero"`
	LastError    string               `json:"last_error,omitempty"`
	CreatedAt    time.Time            `json:"created_at"`
}

type LogDestinationList struct {
	Items    []LogDestination     `json:"items"`
	Included bool                 `json:"included"`
	Limit    int                  `json:"limit"`
	Kinds    []LogDestinationKind `json:"kinds"`
	Sites    []string             `json:"datadog_sites"`
}

type LogDestinationRequest struct {
	Kind    LogDestinationKind `json:"kind"`
	URL     string             `json:"url,omitempty"`
	Site    string             `json:"site,omitempty"`
	Headers map[string]string  `json:"headers,omitempty"`
	APIKey  string             `json:"api_key,omitempty"`
}

type LogLine struct {
	At     time.Time      `json:"at"`
	Line   string         `json:"line"`
	Stream string         `json:"stream"`
	Env    string         `json:"env"`
	Unit   string         `json:"unit,omitempty"`
	Host   string         `json:"host,omitempty"`
	JSON   map[string]any `json:"json,omitempty"`
}

type LogPage struct {
	Items      []LogLine  `json:"items"`
	SearchedTo *time.Time `json:"searched_to,omitempty"`
}

type LogHour struct {
	At    time.Time `json:"at"`
	Lines int64     `json:"lines"`
}

type LogHours struct {
	Items []LogHour `json:"items"`
}

type ErrorGroup struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Culprit   string    `json:"culprit,omitempty"`
	Level     string    `json:"level,omitempty"`
	Status    string    `json:"status"`
	Count     int       `json:"count"`
	Users     int       `json:"users"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

type ErrorSample struct {
	ID        string            `json:"id"`
	At        time.Time         `json:"at"`
	Message   string            `json:"message,omitempty"`
	Frames    []ErrorFrame      `json:"frames"`
	Tags      map[string]any    `json:"tags,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
	Group     *ErrorGroup       `json:"group,omitempty"`
	Recent    []ErrorOccurrence `json:"recent,omitempty"`
	FixPrompt string            `json:"fix_prompt,omitempty"`
}

type ErrorOccurrence struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Message   string    `json:"message,omitempty"`
	RequestID string    `json:"request_id,omitempty"`
}

type ErrorFrame struct {
	Function string `json:"function,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	InApp    bool   `json:"in_app"`
}

type TraceSummary struct {
	TraceID    string    `json:"trace_id"`
	RequestID  string    `json:"request_id"`
	Env        string    `json:"env"`
	Name       string    `json:"name"`
	Method     string    `json:"method,omitempty"`
	Path       string    `json:"path,omitempty"`
	StatusCode int       `json:"status_code,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	DurationMS float64   `json:"duration_ms"`
	Spans      int       `json:"spans"`
	Errors     int       `json:"errors"`
}

type TraceUsage struct {
	SpansToday int64 `json:"spans_today"`
	Limit      int64 `json:"limit"`
}

type TraceList struct {
	Items         []TraceSummary `json:"items"`
	RetentionDays int            `json:"retention_days"`
	Usage         TraceUsage     `json:"usage"`
}

type TraceSpan struct {
	SpanID        string         `json:"span_id"`
	ParentSpanID  string         `json:"parent_span_id"`
	Name          string         `json:"name"`
	Kind          string         `json:"kind"`
	Service       string         `json:"service"`
	StartedAt     time.Time      `json:"started_at"`
	OffsetMS      float64        `json:"offset_ms"`
	DurationMS    float64        `json:"duration_ms"`
	Status        string         `json:"status"`
	StatusMessage string         `json:"status_message"`
	Attributes    map[string]any `json:"attributes"`
	Events        []TraceEvent   `json:"events"`
}

type TraceEvent struct {
	Name       string         `json:"name"`
	OffsetMS   float64        `json:"offset_ms"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

type TraceDetail struct {
	TraceID    string      `json:"trace_id"`
	RequestID  string      `json:"request_id"`
	Env        string      `json:"env"`
	StartedAt  time.Time   `json:"started_at"`
	DurationMS float64     `json:"duration_ms"`
	Spans      []TraceSpan `json:"spans"`
	Truncated  bool        `json:"truncated"`
}

type CustomerStatus string

const (
	CustomerInvited CustomerStatus = "invited"
	CustomerActive  CustomerStatus = "active"
	CustomerBlocked CustomerStatus = "blocked"
)

type Customer struct {
	ID         string         `json:"id"`
	Email      string         `json:"email"`
	Name       string         `json:"name,omitempty"`
	Status     CustomerStatus `json:"status"`
	InvitedBy  string         `json:"invited_by,omitempty"`
	InviteURL  string         `json:"invite_url,omitempty"`
	LastSeenAt time.Time      `json:"last_seen_at,omitzero"`
	CreatedAt  time.Time      `json:"created_at"`
}

type CustomerList struct {
	Items  []Customer `json:"items"`
	Signup bool       `json:"signup"`
}

type WebhookSource struct {
	Name        string    `json:"name"`
	Preset      string    `json:"preset"`
	URL         string    `json:"url"`
	Handler     string    `json:"handler"`
	Secret      string    `json:"secret"`
	SecretSet   bool      `json:"secret_set"`
	IPAllowlist []string  `json:"ip_allowlist"`
	Events      int       `json:"events"`
	Unverified  float64   `json:"unverified_rate"`
	LastEventAt time.Time `json:"last_event_at,omitzero"`
}

type DeliveryStatus string

const (
	DeliveryQueued    DeliveryStatus = "queued"
	DeliveryDelivered DeliveryStatus = "delivered"
	DeliveryFailed    DeliveryStatus = "failed"
	DeliveryDead      DeliveryStatus = "dead"
	DeliverySkipped   DeliveryStatus = "skipped"
)

type WebhookEvent struct {
	ID         string            `json:"id"`
	Source     string            `json:"source"`
	ReceivedAt time.Time         `json:"received_at"`
	Verified   bool              `json:"verified"`
	Reason     string            `json:"reason,omitempty"`
	Status     DeliveryStatus    `json:"delivery_status"`
	Attempts   int               `json:"attempts"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	LastError  *DeliveryError    `json:"last_error,omitempty"`
}

type DeliveryError struct {
	Status int    `json:"status"`
	Error  string `json:"error"`
}

type InboxDomainStatus string

const (
	InboxDomainPending  InboxDomainStatus = "pending"
	InboxDomainVerified InboxDomainStatus = "verified"
)

type InboxDomain struct {
	ID         string            `json:"id"`
	Domain     string            `json:"domain"`
	Status     InboxDomainStatus `json:"status"`
	DNSRecords []DNSRecord       `json:"dns_records"`
	CreatedAt  time.Time         `json:"created_at"`
	VerifiedAt time.Time         `json:"verified_at,omitzero"`
}

type InboxDomainRequest struct {
	Domain string `json:"domain"`
}

type InboxMessage struct {
	ID          string         `json:"id"`
	ReceivedAt  time.Time      `json:"received_at"`
	From        string         `json:"from"`
	Recipient   string         `json:"recipient"`
	Subject     string         `json:"subject"`
	Attachments int            `json:"attachments"`
	Status      DeliveryStatus `json:"status"`
	Reason      string         `json:"reason,omitempty"`
	Attempts    int            `json:"attempts"`
}

type Inbox struct {
	Declared  bool           `json:"declared"`
	Available bool           `json:"available"`
	Included  bool           `json:"included"`
	Address   string         `json:"address"`
	Handler   string         `json:"handler"`
	AllowFrom []string       `json:"allow_from"`
	Domains   []InboxDomain  `json:"domains"`
	Recent    []InboxMessage `json:"recent"`
}
