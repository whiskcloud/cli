package apitypes

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/whisk-run/contract/connect"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/graph"
	"github.com/whisk-run/contract/status"
)

func TypeScript() (string, error) { return render(wireTypes(), enumSets(), "") }

type Enum struct {
	typ reflect.Type
	set enumSet
}

func EnumOf[T ~string](name, list string, values ...T) Enum {
	t, e := enumOf(name, list, values...)
	return Enum{typ: t, set: e}
}

func (e Enum) Type() reflect.Type { return e.typ }

func (e Enum) Values() []string { return append([]string(nil), e.set.values...) }

func TypeScriptWith(regen string, types []any, extra []Enum) (string, error) {
	all := enumSets()
	for _, e := range extra {
		if _, dup := all[e.typ]; dup {
			return "", fmt.Errorf("%s is listed twice", e.typ)
		}
		all[e.typ] = e.set
	}
	return render(append(wireTypes(), types...), all, regen)
}

type typeParam struct{}

type generic struct {
	name, param string
	sample      any
}

type enumSet struct {
	name, list string
	values     []string
}

func enumOf[T ~string](name, list string, values ...T) (reflect.Type, enumSet) {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return reflect.TypeFor[T](), enumSet{name: name, list: list, values: out}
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
	named{"SpendCap", connect.SpendCap{}}, GrantConnectionRequest{}, SpendCapRequest{}, ConnectionLimitsRequest{}, ConnectionStateRequest{}, ConnectionsChanged{},
	named{"ConnectionSignInSummary", connect.SignInSummary{}}, ConnectionSignIn{}, SignInRequest{}, SignInStart{},
	GrantRef{}, KeyValue{}, ApproveDeployRequest{}, ApprovedDeploy{}, ConfirmCodeRequest{}, ConfirmCode{}, ConfirmRequest{}, Confirmed{},
	GitHubRepo{}, GitHubInstallation{}, GitHubOverview{},
	GitHubBranch{}, GitHubLink{},
}

type named struct {
	name   string
	sample any
}

func render(types []any, enums map[reflect.Type]enumSet, regen string) (string, error) {
	r := renderer{enums: enums, names: map[reflect.Type]string{}}
	for _, t := range types {
		switch v := t.(type) {
		case generic:
			r.names[reflect.TypeOf(v.sample)] = v.name
		case named:
			r.names[reflect.TypeOf(v.sample)] = v.name
		default:
			r.names[reflect.TypeOf(v)] = reflect.TypeOf(v).Name()
		}
	}
	var b strings.Builder
	b.WriteString(headerFor(regen))
	used := r.enumsUsed(types)
	for _, e := range used {
		quoted := make([]string, len(e.values))
		for i, v := range e.values {
			quoted[i] = fmt.Sprintf("%q", v)
		}
		fmt.Fprintf(&b, "\nexport const %s = [%s] as const;\nexport type %s = (typeof %s)[number];\n",
			e.list, strings.Join(quoted, ", "), e.name, e.list)
		if e.name == "DeployStatus" {
			b.WriteString(deploySets())
		}
	}
	for _, t := range types {
		var name, param string
		var rt reflect.Type
		switch v := t.(type) {
		case generic:
			name, param, rt = v.name+"<"+v.param+">", v.param, reflect.TypeOf(v.sample)
		case named:
			name, rt = v.name, reflect.TypeOf(v.sample)
		default:
			rt = reflect.TypeOf(v)
			name = rt.Name()
		}
		body, err := r.object(rt, param)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		fmt.Fprintf(&b, "\nexport type %s = %s;\n", name, body)
	}
	return b.String(), nil
}

func headerFor(regen string) string {
	out := "// Generated from the Go wire types; do not edit."
	if regen != "" {
		out += " Change the Go types,\n// then run: " + regen
	}
	return out + "\n// Times are RFC 3339 strings; a field marked ? is absent when Go omits it.\n"
}

type renderer struct {
	enums map[reflect.Type]enumSet
	names map[reflect.Type]string
}

func (r renderer) enumsUsed(types []any) []enumSet {
	var out []enumSet
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		if seen[t] {
			return
		}
		seen[t] = true
		if e, ok := r.enums[t]; ok {
			out = append(out, e)
			return
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			walk(t.Elem())
		case reflect.Struct:
			for i := range t.NumField() {
				walk(t.Field(i).Type)
			}
		default:
		}
	}
	for _, t := range types {
		switch v := t.(type) {
		case generic:
			walk(reflect.TypeOf(v.sample))
		case named:
			walk(reflect.TypeOf(v.sample))
		default:
			walk(reflect.TypeOf(v))
		}
	}
	return out
}

var (
	timeType  = reflect.TypeFor[time.Time]()
	paramType = reflect.TypeFor[typeParam]()
	rawType   = reflect.TypeFor[json.RawMessage]()
)

func (r renderer) object(t reflect.Type, param string) (string, error) {
	fields, err := r.fields(t, param)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 {
		return "Record<string, never>", nil
	}
	return "{\n" + strings.Join(fields, "\n") + "\n}", nil
}

func (r renderer) fields(t reflect.Type, param string) ([]string, error) {
	var out []string
	own := ownJSONNames(t)
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" && opts == "" {
			continue
		}
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			inner, err := r.fields(f.Type, param)
			if err != nil {
				return nil, err
			}
			out = append(out, slices.DeleteFunc(inner, func(line string) bool { return own[fieldName(line)] })...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		flags := strings.Split(opts, ",")
		omit := slices.Contains(flags, "omitempty") || slices.Contains(flags, "omitzero")
		ft := f.Type
		nullable := false
		if ft.Kind() == reflect.Pointer {
			ft, nullable = ft.Elem(), !omit
		}
		ts, err := r.expr(ft, param)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		if nullable {
			ts += " | null"
		}
		mark := ""
		if omit {
			mark = "?"
		}
		out = append(out, fmt.Sprintf("  %s%s: %s;", name, mark, ts))
	}
	return out, nil
}

func (r renderer) expr(t reflect.Type, param string) (string, error) {
	if t == paramType && param != "" {
		return param, nil
	}
	if t == timeType {
		return "string", nil
	}
	if t == rawType {
		return "unknown", nil
	}
	if e, ok := r.enums[t]; ok {
		return e.name, nil
	}
	if n, ok := r.names[t]; ok {
		return n, nil
	}
	switch t.Kind() {
	case reflect.String:
		if t.PkgPath() != "" {
			return "", fmt.Errorf("%s is a named string with no values listed in enums", t)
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
		inner, err := r.expr(t.Elem(), param)
		return inner + " | null", err
	case reflect.Array:
		inner, err := r.expr(t.Elem(), param)
		return "[" + strings.Join(slices.Repeat([]string{inner}, t.Len()), ", ") + "]", err
	case reflect.Slice:
		inner, err := r.expr(t.Elem(), param)
		if strings.ContainsAny(inner, " |{") {
			return "Array<" + inner + ">", err
		}
		return inner + "[]", err
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return "", fmt.Errorf("%s: a JSON object's keys are strings", t)
		}
		inner, err := r.expr(t.Elem(), param)
		return "Record<string, " + inner + ">", err
	case reflect.Struct:
		if t.Name() != "" {
			return "", fmt.Errorf("%s is not among the types written out", t)
		}
		fields, err := r.fields(t, param)
		if err != nil {
			return "", err
		}
		return "{ " + strings.TrimSpace(strings.Join(trimEach(fields), " ")) + " }", nil
	default:
		return "", fmt.Errorf("%s has no JSON shape", t)
	}
}

func trimEach(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimSpace(l)
	}
	return out
}

var more = &additions{enums: map[reflect.Type]enumSet{}}

type additions struct {
	mu    sync.Mutex
	wire  []any
	enums map[reflect.Type]enumSet
}

func (a *additions) addWire(types ...any) struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wire = append(a.wire, types...)
	return struct{}{}
}

func (a *additions) addEnum(t reflect.Type, e enumSet) struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.enums[t] = e
	return struct{}{}
}

func wireTypes() []any {
	more.mu.Lock()
	defer more.mu.Unlock()
	return append(slices.Clone(baseWire), more.wire...)
}

func enumSets() map[reflect.Type]enumSet {
	more.mu.Lock()
	defer more.mu.Unlock()
	all := maps.Clone(baseEnums)
	maps.Copy(all, more.enums)
	return all
}

func ownJSONNames(t reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case !f.IsExported(), name == "-" && opts == "", f.Anonymous && name == "":
		case name == "":
			out[f.Name] = true
		default:
			out[name] = true
		}
	}
	return out
}

func fieldName(line string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(line), ":")
	return strings.TrimSuffix(name, "?")
}

func deploySets() string {
	list := func(name string, values []status.Deploy) string {
		quoted := make([]string, len(values))
		for i, v := range values {
			quoted[i] = fmt.Sprintf("%q", string(v))
		}
		return fmt.Sprintf("export const %s: ReadonlyArray<DeployStatus> = [%s];\n", name, strings.Join(quoted, ", "))
	}
	steps := append(status.Filter(func(d status.Deploy) bool { return !d.Finished() }), status.DeployLive)
	return list("DEPLOYS_FINISHED", status.Filter(status.Deploy.Finished)) + list("DEPLOY_STEPS", steps)
}
