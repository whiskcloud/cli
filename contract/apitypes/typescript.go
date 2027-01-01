package apitypes

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/whisk-run/contract/connect"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/graph"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/status"
)

type Enum struct {
	typ reflect.Type
	set enumSet
}

func (e Enum) Type() reflect.Type { return e.typ }

func (e Enum) Values() []string { return slices.Concat(e.set.values) }

type typeParam struct{}

type generic struct {
	name, param string
	sample      any
}

type enumSet struct {
	name, list string
	values     []string
}

var baseEnums = func() map[reflect.Type]enumSet {
	m := map[reflect.Type]enumSet{}
	add := func(t reflect.Type, e enumSet) { m[t] = e }
	add(enumOf("DeployStatus", "DEPLOY_STATUSES", status.Deploys()...))
	add(enumOf("OrgStatus", "ORG_STATUSES", status.Orgs()...))
	add(enumOf("AppStatus", "APP_STATUSES", status.Apps()...))
	add(enumOf("NodeStatus", "NODE_STATUSES", status.Nodes()...))
	add(enumOf("Role", "ROLES", RoleOwner, RoleAdmin, RoleDeveloper, RoleBilling, RoleMember, RoleSupport))
	add(enumOf("MemberKind", "MEMBER_KINDS", KindMember, KindGuest))
	add(enumOf("MemberStatus", "MEMBER_STATUSES", MemberInvited, MemberActive))
	add(enumOf("AppState", "APP_STATES", AppNew, AppRunning, AppSleeping, AppStarting, AppBroken, AppBlocked))
	add(enumOf("EnvironmentStatus", "ENVIRONMENT_STATUSES", EnvironmentActive, EnvironmentSleeping))
	add(enumOf("BuildStatus", "BUILD_STATUSES", status.Builds()...))
	add(enumOf("FrozenReason", "FROZEN_REASONS", FrozenPayment, FrozenOperator, FrozenInactive, FrozenAbuse))
	add(enumOf("ShreddingFor", "SHREDDING_REASONS", ShreddingDeleted, ShreddingPayment, ShreddingInactive, ShreddingOperator, ShreddingAbuse))
	add(enumOf("SecretScope", "SECRET_SCOPES", ScopeOrg, ScopeApp))
	add(enumOf("GrantKind", "GRANT_KINDS", GrantConnection, GrantSecret, GrantAccess, GrantData))
	add(enumOf("RehearsalStatus", "REHEARSAL_STATUSES", RehearsalRunning, RehearsalClean, RehearsalChanged, RehearsalFailed, RehearsalStopped))
	add(enumOf("DataRollbackState", "DATA_ROLLBACK_STATES", DataRollbackWaiting, DataRollbackHeld, DataRollbackRestored, DataRollbackGivenBack, DataRollbackUnchanged))
	add(enumOf("UpdateHoldState", "UPDATE_HOLD_STATES", UpdateHoldHeld, UpdateHoldSwitched, UpdateHoldPutBack, UpdateHoldUnchanged, UpdateHoldReleased))
	add(enumOf("ConnectionEnvironment", "CONNECTION_ENVIRONMENTS", ConnectionProduction, ConnectionPreviews))
	add(enumOf("ProductKind", "PRODUCT_KINDS", ProductManaged, ProductForks))
	add(enumOf("SuggestionStatus", "SUGGESTION_STATUSES", SuggestionOpen, SuggestionReplaced, SuggestionDeclined, SuggestionTaken))
	add(enumOf("SuggestionLicence", "SUGGESTION_LICENCES", SuggestionMIT))
	add(enumOf("ConnectionState", "CONNECTION_STATES", ConnectionActive, ConnectionPaused, ConnectionRevoked))
	add(enumOf("AIPeriod", "AI_PERIODS", AIDay, AIWeek, AIMonth, AITotal))
	add(enumOf("BrokerDrop", "BROKER_DROPS", BrokerDropped, BrokerUnreachable))
	add(enumOf("SignInState", "SIGN_IN_STATES", SignInNeeded, SignInActive, SignInLapsed))
	add(enumOf("ProviderRevocation", "PROVIDER_REVOCATIONS", ProviderRevoked, ProviderFailed, ProviderNotSupported, ProviderNoneHeld, ProviderUnknown))
	add(enumOf("SecretReader", "SECRET_READERS", ReaderContainer, ReaderPlatform, ReaderBreakglass))
	add(enumOf("SubjectKind", "SUBJECT_KINDS", SubjectUser, SubjectGroup, SubjectEveryone, SubjectCustomer))
	add(enumOf("Audience", "AUDIENCES", AudienceTeam, AudienceCustomer))
	add(enumOf("OpeningKind", "OPENING_KINDS", OpeningRoute, OpeningFiles, OpeningMCP, OpeningApps, OpeningWebhook, OpeningEmail, OpeningRest))
	add(enumOf("OpeningWho", "OPENING_WHO", OpenAnyone, OpenSignedIn, OpenAssistants, OpenApps, OpenChecked))
	add(enumOf("DomainKind", "DOMAIN_KINDS", DomainPlatform, DomainCustom, DomainBusiness, DomainFormer))
	add(enumOf("CertStatus", "CERT_STATUSES", CertNone, CertPending, CertIssued, CertManaged))
	add(enumOf("DomainStatus", "DOMAIN_STATUSES", DomainPendingDNS, DomainPendingCertificate, DomainActive))
	add(enumOf("DomainAddedBy", "DOMAIN_ADDERS", DomainAddedByTeam, DomainAddedByApp))
	add(enumOf("SignInMethod", "SIGN_IN_METHODS", MethodPasskey, MethodPassword, MethodCode, MethodApp, MethodSSO, MethodTest, MethodShowcase))
	add(enumOf("ActorKind", "ACTOR_KINDS", ActorUser, ActorAgent, ActorSystem, ActorOperator, ActorService))
	add(enumOf("DeviceStatus", "DEVICE_STATUSES", DevicePending, DeviceApproved, DeviceDenied, DeviceExpired))
	add(enumOf("DeviceScope", "DEVICE_SCOPES", DeviceScopeApp, DeviceScopeOrg, DeviceScopePick, DeviceScopeNew))
	add(enumOf("LoginScope", "LOGIN_SCOPES", LoginScopeAccount, LoginScopeBusiness, LoginScopeApp))
	add(enumOf("FeedbackKind", "FEEDBACK_KINDS", FeedbackBug, FeedbackDifficulty, FeedbackIdea, FeedbackPraise))
	add(enumOf("FeedbackStatus", "FEEDBACK_STATUSES", FeedbackOpen, FeedbackResolved))
	add(enumOf("Interval", "INTERVALS", Monthly, Yearly))
	add(enumOf("InvoiceStatus", "INVOICE_STATUSES", InvoiceDraft, InvoiceOpen, InvoicePaid, InvoiceUncollectible, InvoiceVoid))
	add(enumOf("PayKind", "PAY_KINDS", PaySubscribe, PayCard, PayInvoice))
	add(enumOf("PayInterval", "PAY_INTERVALS", PayMonthly, PayYearly, PayNoInterval))
	add(enumOf("PayStepKind", "PAY_STEP_KINDS", StepSetup, StepPayment, StepDone))
	add(enumOf("ApprovalStatus", "APPROVAL_STATUSES", ApprovalPending, ApprovalApproved, ApprovalRejected, ApprovalExpired))
	add(enumOf("PersonRequestStatus", "PERSON_REQUEST_STATUSES", PersonRequestPending, PersonRequestApproved, PersonRequestDeclined, PersonRequestFailed, PersonRequestExpired))
	add(enumOf("PersonRequestAskedOf", "PERSON_REQUEST_ASKED_OF", AskedOfPerson, AskedOfOwners))
	add(enumOf("DemoCopyStatus", "DEMO_COPY_STATUSES", DemoCopyPaying, DemoCopyExpired, DemoCopyQueued, DemoCopyRunning, DemoCopyDone, DemoCopyFailed))
	add(enumOf("DemoLicence", "DEMO_LICENCES", LicenceActive, LicencePastDue, LicenceEnding, LicenceEnded))
	add(enumOf("DemoCopyStep", "DEMO_COPY_STEPS", DemoStepApp, DemoStepCode, DemoStepSecrets, DemoStepFiles, DemoStepDatabase, DemoStepDone))
	add(enumOf("NotificationChannel", "NOTIFICATION_CHANNELS", ChannelEmail, ChannelSlack, ChannelWebhook))
	add(enumOf("ExportStatus", "EXPORT_STATUSES", ExportQueued, ExportRunning, ExportDone, ExportFailed, ExportExpired))
	add(enumOf("EmailProvider", "EMAIL_PROVIDERS", EmailPlatform, EmailSMTP))
	add(enumOf("EmailDomainStatus", "EMAIL_DOMAIN_STATUSES", EmailDomainPending, EmailDomainVerified, EmailDomainPaused))
	add(enumOf("EmailSendStatus", "EMAIL_SEND_STATUSES", EmailSendSent, EmailSendDelayed, EmailSendDelivered, EmailSendFailed, EmailSendBounced, EmailSendComplained))
	add(enumOf("BucketProvider", "BUCKET_PROVIDERS", BucketPlatform, BucketBYO))
	add(enumOf("UploadStatus", "UPLOAD_STATUSES", UploadAuthorised, UploadClean, UploadInfected, UploadUnscanned, UploadMissing))
	add(enumOf("Visibility", "VISIBILITIES", VisibilityPrivate, VisibilityPublic))
	add(enumOf("MediaStatus", "MEDIA_STATUSES", MediaPending, MediaConverting, MediaReady, MediaFailed, MediaHeld))
	add(enumOf("MediaKind", "MEDIA_KINDS", MediaVideo, MediaAudio))
	add(enumOf("PackageSeverity", "PACKAGE_SEVERITIES", SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityUnknown))
	add(enumOf("PackageWhere", "PACKAGE_LOCATIONS", FoundInImage, FoundInSource))
	add(enumOf("PackageReach", "PACKAGE_REACH", ReachCalled, ReachNotCalled, ReachUnknown))
	add(enumOf("ScanStatus", "SCAN_STATUSES", ScanQueued, ScanRunning, ScanDone, ScanFailed, ScanSkipped))
	add(enumOf("ScanTrigger", "SCAN_TRIGGERS", ScanOnDeploy, ScanDaily, ScanOnRequest))
	add(enumOf("LogDestinationKind", "LOG_DESTINATION_KINDS", LogToHTTPS, LogToDatadog, LogToOTLP))
	add(enumOf("LogDestinationStatus", "LOG_DESTINATION_STATUSES", LogSending, LogWaiting, LogFailing, LogStopped))
	add(enumOf("CustomerStatus", "CUSTOMER_STATUSES", CustomerInvited, CustomerActive, CustomerBlocked))
	add(enumOf("DeliveryStatus", "DELIVERY_STATUSES", DeliveryQueued, DeliveryDelivered, DeliveryFailed, DeliveryDead, DeliverySkipped))
	add(enumOf("InboxDomainStatus", "INBOX_DOMAIN_STATUSES", InboxDomainPending, InboxDomainVerified))
	add(enumOf("CdnStatus", "CDN_STATUSES", CdnOff, CdnStarting, CdnSwitching, CdnLive, CdnStopping))
	add(enumOf("CdnDirectReason", "CDN_DIRECT_REASONS", CdnThrough, CdnBare, CdnBusiness, CdnPreview))
	add(enumOf("GitHubBranchState", "GITHUB_BRANCH_STATES", BranchInSync, BranchWaiting, BranchRefused))
	add(enumOf("GitHubLinkStatus", "GITHUB_LINK_STATUSES", GitHubLinkActive, GitHubLinkBroken))
	add(enumOf("StepKind", "STEP_KINDS", graph.KindRun, graph.KindApproval, graph.KindSleep, graph.KindWait))
	return m
}()

var baseWire = []any{
	generic{name: "Page", param: "T", sample: Page[typeParam]{}},
	generic{name: "List", param: "T", sample: List[typeParam]{}},
	named{"ErrorDetail", werrors.Detail{}}, named{"ErrorBody", werrors.Body{}},
	Org{}, Timeline{}, Support{}, Comp{}, User{}, Member{}, Group{},
	App{}, AppProblem{}, AppStart{}, AppMemory{}, AppMemoryHistory{}, AppMemoryPoint{}, AppPromoted{}, AppBoosted{}, AppNeedsUpgrade{}, AppFork{}, ManagedRelease{}, ManagedProduct{}, Managed{}, ManagedAddRequest{}, BackupPoint{}, BackupPoints{},
	Environment{}, Build{}, Phase{}, Deploy{}, Rehearsal{}, RehearsedTable{}, RehearsedColumn{}, DataRollback{}, UpdateHold{}, DeployEvent{}, Warning{}, ForkUpdate{}, ForkChanges{}, ForkChange{}, ForkUnreadable{}, ForkProblem{}, ForkSuggestion{}, ForkSuggestions{}, ForkSuggestRequest{}, ForkChannelRequest{}, ForkDetail{},
	Secret{}, SecretVersion{}, SecretRead{}, Grant{}, Access{}, Opening{}, Domain{}, Token{}, Session{},
	Whoami{}, WhoamiIdentity{}, WhoamiShowcase{}, WhoamiToken{}, NotInLogin{}, AuditEvent{}, Manifest{}, Validation{}, CallConsent{},
	DeviceCode{}, DeviceToken{}, DeviceInfo{}, RequestedFrom{}, DeviceCodeRequest{}, GitPassword{}, TokenRenewal{},
	DeviceSuggestion{}, Login{}, LoginBusiness{}, LoginBusinessRequest{},
	OrgHome{}, HomeCounts{}, OrgVisits{}, AppVisits{}, NeedsYou{}, AppListing{}, ListingValues{}, AppAccess{}, HomeLayout{}, HomeApp{}, ValidationListing{},
	CreateOrgRequest{}, PatchOrgRequest{}, ConfirmOrgRequest{}, InviteRequest{}, PersonAppsRequest{}, PatchMemberRequest{},
	GroupRequest{}, GroupMembersRequest{}, CreateAppRequest{}, PatchAppRequest{}, AlwaysOnRequest{}, AlwaysOnResult{}, RenameAppRequest{}, ValidateRequest{},
	AccessRequest{}, CreateDeployRequest{}, RollbackWithDataRequest{}, DeclareSecretRequest{}, SecretValueRequest{},
	RollbackSecretRequest{}, ShareSecretRequest{}, SharedSecret{}, DomainRequest{}, DeployKeyResponse{}, DeviceApproveRequest{},
	OwnFeedback{}, OwnFeedbackPage{}, FeedbackReceipt{},
	Plan{}, PricingRow{}, Pricing{}, Invoice{}, NextInvoice{}, Card{}, Trial{}, FreeApp{}, BillingPrivate{}, PlanNext{}, Billing{}, BillingHosting{}, BillingComp{}, BillingPromoted{}, BillingReferrals{}, BillingLicence{},
	PlanCheckout{}, PlanQuote{}, PayPage{}, PostalAddress{}, CustomerDetails{}, CustomerTaxID{},
	PayDetails{}, PayStep{},
	named{"Graph", graph.Graph{}}, named{"GraphStep", graph.Step{}},
	Run{}, RunStep{}, Parked{}, RunsHold{}, RunList{}, WorkflowFunction{}, Trigger{}, Drift{},
	FunctionGraph{}, Approval{},
	DeletedApp{}, Branch{}, StartPreviewRequest{}, StartedPreview{}, OrgDomain{}, OrgDomainApp{},
	OrgDomainRequest{}, MintedToken{}, Demo{}, DemoRequest{}, DemoPeopleRequest{}, DemoPerson{}, DemoCopy{}, DemoOffer{}, DemoBusiness{}, DemoCopyRequest{}, NewDemoBusiness{},
	OrgSettings{}, SSOSettings{}, LogHiding{}, DNSRecord{}, OrgSettingsRequest{}, SSORequest{},
	Preferences{}, Trust{}, TrustBackups{}, TrustAccess{}, TrustStatus{}, Export{},
	AccountExport{}, ExportProfile{}, ExportMembership{}, ExportSession{}, ExportPasskey{},
	ExportToken{}, ExportAuditEvent{}, ExportFeedback{}, LastOwnerOrg{}, PersonRequest{}, PersonRequestAnswer{},
	EmailDomain{}, PatchEmailDomainRequest{}, EmailAttachment{}, EmailStatus{}, EmailSend{}, EmailSendEvent{}, EmailProviderRequest{}, EmailProviderSet{}, StorageInfo{}, StorageProviderRequest{},
	StorageProviderSet{}, AppStorage{}, Upload{}, UploadMedia{}, UploadImage{}, MediaLink{},
	MediaLinks{}, MediaLinkKey{}, PackageFinding{},
	PackageCounts{}, PackageScan{}, Packages{}, SecurityFix{}, OrgPackages{}, AppPackages{}, LogDestination{}, LogDestinationList{},
	LogDestinationRequest{}, LogLine{}, LogPage{}, LogHour{}, LogHours{}, ErrorGroup{}, ErrorSample{}, ErrorOccurrence{}, ErrorFrame{},
	AppAnalytics{}, AnalyticsCount{}, AnalyticsCrawler{}, AnalyticsShares{}, AnalyticsShare{}, AnalyticsAI{}, AnalyticsOpen{}, AnalyticsFilters{}, AnalyticsRow{},
	AppVisitors{}, AnalyticsVisitor{}, AnalyticsVisitorSteps{}, AnalyticsStep{}, AnalyticsChart{}, AnalyticsChartPoint{}, AnalyticsChartLimits{}, AnalyticsFunnel{}, AnalyticsFunnelStep{}, AnalyticsPrevious{}, AnalyticsTotals{}, AnalyticsTable{}, AnalyticsTableRow{}, AnalyticsChanges{}, AnalyticsChange{}, AppTraffic{}, TrafficRow{}, AppTrafficRequests{}, TrafficRequest{},
	AppCrawlers{}, CrawlerSummary{}, CrawlerPage{}, CrawlerStatus{}, CrawlerJourney{}, CrawlerJourneyDetail{}, CrawlerRequest{},
	TraceSummary{}, TraceUsage{}, TraceList{}, TraceSpan{}, TraceEvent{}, TraceDetail{}, Customer{},
	CustomerList{}, WebhookSource{}, WebhookEvent{}, DeliveryError{},
	Inbox{}, InboxDomain{}, InboxDomainRequest{}, InboxMessage{}, InboxAddress{}, InboxAddressRequest{}, InboxAddresses{},
	CdnHostname{}, AppCdn{}, CdnPurgeRequest{}, CdnPurge{},
	named{"ConnectionSummary", connect.Summary{}}, named{"ConnectionOperationSummary", connect.SummaryOperation{}},
	named{"ConnectionSecretUse", connect.Use{}}, named{"ConnectionOperation", connect.Operation{}}, GrantNeeded{}, GrantAI{}, ConnectionGrant{}, Connection{}, ConnectionKeypair{},
	named{"ConnectionAISummary", connect.AISummary{}}, named{"ConnectionAIPart", connect.AIPart{}}, ConnectionAI{}, AIWindow{}, AIUnreadable{},
	named{"SpendCap", connect.SpendCap{}}, GrantConnectionRequest{}, DeclineConnectionRequest{}, SpendCapRequest{}, ConnectionLimitsRequest{}, ConnectionStateRequest{}, ConnectionsChanged{},
	named{"ConnectionSignInSummary", connect.SignInSummary{}}, ConnectionSignIn{}, SignInRequest{}, SignInStart{},
	GrantRef{}, KeyValue{}, ApproveDeployRequest{}, ApprovedDeploy{}, ConfirmCodeRequest{}, ConfirmCode{}, ConfirmRequest{}, Confirmed{},
	GitHubRepo{}, GitHubInstallation{}, GitHubOverview{},
	GitHubBranch{}, GitHubLink{},
}

type named struct {
	name   string
	sample any
}

type declaration struct {
	name   string
	param  string
	sample any
}

func declared(t any) declaration {
	switch v := t.(type) {
	case generic:
		return declaration{name: v.name, param: v.param, sample: v.sample}
	case named:
		return declaration{name: v.name, sample: v.sample}
	}
	return declaration{sample: t}
}

type shape struct {
	kind    reflect.Kind
	keyKind reflect.Kind
	name    string
	pkg     string
	text    string
	length  int
	elem    int
	members []member
	instant bool
	raw     bool
	param   bool
	isEnum  bool
	enum    enumSet
	aliased bool
	alias   string
}

type member struct {
	name      string
	exported  bool
	anonymous bool
	json      string
	of        int
}

type written struct {
	label string
	param string
	at    int
}

type describer struct {
	names  map[reflect.Type]string
	enums  map[reflect.Type]enumSet
	shapes []shape
	seen   map[reflect.Type]int
}

func labelled(name, param string) string {
	if param == "" {
		return name
	}
	return name + "<" + param + ">"
}

func typescript(shapes []shape, decls []written, regen string) (string, error) {
	r := renderer{shapes: shapes}
	enums := over.Map(r.enumsUsed(decls), enumText)
	bodies := over.Map(decls, r.declaration)
	failed := slices.IndexFunc(bodies, func(b rendered) bool { return b.err != nil })
	if failed >= 0 {
		return "", bodies[failed].err
	}
	types := over.Map(bodies, func(b rendered) string { return b.text })
	return strings.Join(slices.Concat([]string{headerFor(regen)}, enums, types), ""), nil
}

type rendered struct {
	text string
	err  error
}

func (r renderer) declaration(d written) rendered {
	body, err := r.object(d.at, d.param)
	if err != nil {
		return rendered{err: fmt.Errorf("%s: %w", d.label, err)}
	}
	return rendered{text: fmt.Sprintf("\nexport type %s = %s;\n", d.label, body)}
}

func quotedList(values []string) string {
	return strings.Join(over.Map(values, func(v string) string { return fmt.Sprintf("%q", v) }), ", ")
}

func enumText(e enumSet) string {
	text := fmt.Sprintf("\nexport const %s = [%s] as const;\nexport type %s = (typeof %s)[number];\n",
		e.list, quotedList(e.values), e.name, e.list)
	if e.name == "DeployStatus" {
		return text + deploySets()
	}
	return text
}

func headerFor(regen string) string {
	return "// Generated from the Go wire types; do not edit." + regenNote(regen) + "\n// Times are RFC 3339 strings; a field marked ? is absent when Go omits it.\n"
}

func regenNote(regen string) string {
	if regen == "" {
		return ""
	}
	return " Change the Go types,\n// then run: " + regen
}

type renderer struct {
	shapes []shape
}

func (r renderer) enumsUsed(decls []written) []enumSet {
	visited := over.Fold(decls, make([]int, 0), func(seen []int, d written) []int { return r.walk(d.at, seen) })
	found := over.Keep(visited, func(at int) bool { return r.shapes[at].isEnum })
	return over.Map(found, func(at int) enumSet { return r.shapes[at].enum })
}

func (r renderer) walk(at int, seen []int) []int {
	if slices.Contains(seen, at) {
		return seen
	}
	s := r.shapes[at]
	with := slices.Concat(seen, []int{at})
	if s.isEnum {
		return with
	}
	switch s.kind {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return r.walk(s.elem, with)
	case reflect.Struct:
		return over.Fold(s.members, with, func(seen []int, m member) []int { return r.walk(m.of, seen) })
	default:
	}
	return with
}

func (r renderer) object(at int, param string) (string, error) {
	fields, err := r.fields(at, param)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 {
		return "Record<string, never>", nil
	}
	return "{\n" + strings.Join(fields, "\n") + "\n}", nil
}

type fieldLines struct {
	lines []string
	err   error
}

func (r renderer) fields(at int, param string) ([]string, error) {
	own := ownJSONNames(r.shapes[at].members)
	found := over.Map(r.shapes[at].members, func(m member) fieldLines { return r.field(m, param, own) })
	failed := slices.IndexFunc(found, func(f fieldLines) bool { return f.err != nil })
	if failed >= 0 {
		return nil, found[failed].err
	}
	return over.Flat(found, func(f fieldLines) []string { return f.lines }), nil
}

func (r renderer) field(m member, param string, own map[string]bool) fieldLines {
	name, opts, _ := strings.Cut(m.json, ",")
	switch {
	case !m.exported, name == "-" && opts == "":
		return fieldLines{}
	case m.anonymous && name == "" && r.shapes[m.of].kind == reflect.Struct:
		return r.embedded(m.of, param, own)
	}
	flags := strings.Split(opts, ",")
	omit := slices.Contains(flags, "omitempty") || slices.Contains(flags, "omitzero")
	ts, err := r.value(m.of, param, omit)
	if err != nil {
		return fieldLines{err: fmt.Errorf("%s: %w", m.name, err)}
	}
	return fieldLines{lines: []string{fmt.Sprintf("  %s%s: %s;", cmp.Or(name, m.name), optionalMark(omit), ts)}}
}

func (r renderer) embedded(at int, param string, own map[string]bool) fieldLines {
	inner, err := r.fields(at, param)
	if err != nil {
		return fieldLines{err: err}
	}
	return fieldLines{lines: over.Keep(inner, func(line string) bool { return !own[fieldName(line)] })}
}

func (r renderer) value(at int, param string, omit bool) (string, error) {
	if r.shapes[at].kind != reflect.Pointer {
		return r.expr(at, param)
	}
	ts, err := r.expr(r.shapes[at].elem, param)
	if omit {
		return ts, err
	}
	return ts + " | null", err
}

func optionalMark(omit bool) string {
	if omit {
		return "?"
	}
	return ""
}

func (r renderer) expr(at int, param string) (string, error) {
	s := r.shapes[at]
	switch {
	case s.param && param != "":
		return param, nil
	case s.instant:
		return "string", nil
	case s.raw:
		return "unknown", nil
	case s.isEnum:
		return s.enum.name, nil
	case s.aliased:
		return s.alias, nil
	}
	switch s.kind {
	case reflect.String:
		if s.pkg != "" {
			return "", fmt.Errorf("%s is a named string with no values listed in enums", s.text)
		}
		return "string", nil
	case reflect.Bool:
		return "boolean", nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "number", nil
	case reflect.Interface:
		return "unknown", nil
	case reflect.Pointer:
		inner, err := r.expr(s.elem, param)
		return inner + " | null", err
	case reflect.Array:
		inner, err := r.expr(s.elem, param)
		return "[" + strings.Join(slices.Repeat([]string{inner}, s.length), ", ") + "]", err
	case reflect.Slice:
		inner, err := r.expr(s.elem, param)
		return arrayOf(inner), err
	case reflect.Map:
		if s.keyKind != reflect.String {
			return "", fmt.Errorf("%s: a JSON object's keys are strings", s.text)
		}
		inner, err := r.expr(s.elem, param)
		return "Record<string, " + inner + ">", err
	case reflect.Struct:
		if s.name != "" {
			return "", fmt.Errorf("%s is not among the types written out", s.text)
		}
		return r.inline(at, param)
	default:
		return "", fmt.Errorf("%s has no JSON shape", s.text)
	}
}

func arrayOf(inner string) string {
	if strings.ContainsAny(inner, " |{") {
		return "Array<" + inner + ">"
	}
	return inner + "[]"
}

func (r renderer) inline(at int, param string) (string, error) {
	fields, err := r.fields(at, param)
	if err != nil {
		return "", err
	}
	return "{ " + strings.TrimSpace(strings.Join(over.Map(fields, strings.TrimSpace), " ")) + " }", nil
}

var more = &additions{enums: map[reflect.Type]enumSet{}}

type additions struct {
	mu    sync.Mutex
	wire  []any
	enums map[reflect.Type]enumSet
}

func ownJSONNames(members []member) map[string]bool {
	return over.Set(over.Keep(over.Map(members, ownName), func(name string) bool { return name != "" }))
}

func ownName(m member) string {
	name, opts, _ := strings.Cut(m.json, ",")
	switch {
	case !m.exported, name == "-" && opts == "", m.anonymous && name == "":
		return ""
	}
	return cmp.Or(name, m.name)
}

func fieldName(line string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(line), ":")
	return strings.TrimSuffix(name, "?")
}

func deploySets() string {
	list := func(name string, values []status.Deploy) string {
		quoted := quotedList(over.Map(values, func(v status.Deploy) string { return string(v) }))
		return fmt.Sprintf("export const %s: ReadonlyArray<DeployStatus> = [%s];\n", name, quoted)
	}
	steps := slices.Concat(status.Filter(func(d status.Deploy) bool { return !d.Finished() }), []status.Deploy{status.DeployLive})
	return list("DEPLOYS_FINISHED", status.Filter(status.Deploy.Finished)) + list("DEPLOY_STEPS", steps)
}

func length(t reflect.Type) int {
	kind := t.Kind()
	switch kind {
	case reflect.Array:
		return t.Len()
	default:
		return 0
	}
}

func keyKind(t reflect.Type) reflect.Kind {
	kind := t.Kind()
	switch kind {
	case reflect.Map:
		return t.Key().Kind()
	default:
		return reflect.Invalid
	}
}
