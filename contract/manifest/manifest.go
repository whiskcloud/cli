package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/connect"
	"github.com/whisk-run/contract/names"
	"github.com/whisk-run/contract/nativeauth"
	"github.com/whisk-run/contract/redirects"
	"github.com/whisk-run/contract/routes"
	"github.com/whisk-run/contract/webhook"
)

type Manifest struct {
	Whisk            int                           `json:"whisk"`
	Name             string                        `json:"name"`
	Title            string                        `json:"title,omitempty"`
	Description      string                        `json:"description,omitempty"`
	Category         string                        `json:"category,omitempty"`
	Routes           Routes                        `json:"routes"`
	Health           Health                        `json:"health"`
	Admin            *Admin                        `json:"admin,omitempty"`
	MCP              *MCP                          `json:"mcp,omitempty"`
	Native           *Native                       `json:"native,omitempty"`
	Database         string                        `json:"database"`
	Migrate          string                        `json:"migrate,omitempty"`
	DatabaseRole     string                        `json:"database_role"`
	Build            Build                         `json:"build"`
	Secrets          []string                      `json:"secrets"`
	Env              map[string]string             `json:"env"`
	Queue            Queue                         `json:"queue"`
	Functions        []Function                    `json:"functions"`
	Webhooks         []Webhook                     `json:"webhooks"`
	Inbox            *Inbox                        `json:"inbox,omitempty"`
	Static           []Static                      `json:"static"`
	Redirects        []redirects.Rule              `json:"redirects"`
	RedirectsFile    string                        `json:"redirects_file,omitempty"`
	Storage          bool                          `json:"storage"`
	KV               bool                          `json:"kv"`
	KVEvict          *bool                         `json:"kv_evict,omitempty"`
	Email            bool                          `json:"email"`
	AlwaysOn         bool                          `json:"always_on"`
	Extensions       []string                      `json:"extensions"`
	B2B              bool                          `json:"b2b"`
	Commerce         string                        `json:"commerce,omitempty"`
	Content          string                        `json:"content,omitempty"`
	Suite            string                        `json:"suite,omitempty"`
	Workers          []Worker                      `json:"workers"`
	Calls            []string                      `json:"calls"`
	AcceptedCallers  *[]string                     `json:"accepted_callers,omitempty"`
	Connections      map[string]connect.Connection `json:"connections"`
	ProposeConns     bool                          `json:"propose_connections"`
	ProposeSecrets   bool                          `json:"propose_secrets"`
	Flags            map[string]Flag               `json:"flags"`
	CustomerIdentity string                        `json:"customer_identity"`
	SignIn           *SignIn                       `json:"sign_in,omitempty"`
	Network          string                        `json:"network,omitempty"`
	Previews         Previews                      `json:"previews"`
	Egress           string                        `json:"egress"`
	Managed          *Managed                      `json:"managed,omitempty"`
	Analytics        *Analytics                    `json:"analytics,omitempty"`
}

type Analytics struct {
	DoNotTrack string `json:"do_not_track,omitempty"`
	Team       string `json:"team,omitempty"`
}

const (
	TeamLeaveOut = "leave_out"
	TeamCount    = "count"
)

func (m Manifest) CountsTeam() bool {
	return m.Analytics != nil && m.Analytics.Team == TeamCount
}

const (
	DoNotTrackRespect = "respect"
	DoNotTrackIgnore  = "ignore"
)

func (m Manifest) RespectsDoNotTrack() bool {
	return m.Analytics == nil || m.Analytics.DoNotTrack != DoNotTrackIgnore
}

const (
	FlagRelease    = "release"
	FlagKillSwitch = "kill-switch"
	FlagPermission = "permission"
)

type Flag struct {
	Kind     string `json:"kind"`
	RemoveBy string `json:"remove_by,omitempty"`
}

type Managed struct {
	Product string `json:"product"`
	Name    string `json:"name"`
}

const (
	EgressOpen   = "open"
	EgressClosed = "closed"
)

type Routes struct {
	Public       []string          `json:"public"`
	Apps         []string          `json:"apps"`
	Challenge    []string          `json:"challenge"`
	CSRFOff      []string          `json:"csrf_off"`
	Headers      map[string]string `json:"headers"`
	DeviceHeader string            `json:"device_header,omitempty"`
}

type SignIn struct {
	Logo       string `json:"logo,omitempty"`
	Colour     string `json:"colour,omitempty"`
	Background string `json:"background,omitempty"`
	Text       string `json:"text,omitempty"`
	Font       string `json:"font,omitempty"`
	Corners    string `json:"corners,omitempty"`
	LogoSHA256 string `json:"logo_sha256,omitempty"`
	LogoType   string `json:"logo_type,omitempty"`
}

const (
	FontWhisk      = "whisk"
	FontSystem     = "system"
	FontSerif      = "serif"
	CornersSquare  = "square"
	CornersRounded = "rounded"
	CornersPill    = "pill"
)

func (s SignIn) LogoPath() string {
	if s.Logo == "" || strings.HasPrefix(s.Logo, "/") || strings.Contains(s.Logo, "\\") {
		return ""
	}
	p := path.Clean(s.Logo)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return ""
	}
	return p
}

type Admin struct {
	Path  string `json:"path"`
	Edit  string `json:"edit,omitempty"`
	Setup string `json:"setup,omitempty"`
}

type MCP struct {
	Path      string   `json:"path"`
	ReadTools []string `json:"read_tools,omitempty"`
}

type Native struct {
	RedirectURIs []string                `json:"redirect_uris,omitempty"`
	Origins      []string                `json:"origins,omitempty"`
	AppleApps    []string                `json:"apple_apps,omitempty"`
	AndroidApps  []nativeauth.AndroidApp `json:"android_apps,omitempty"`
}

type Health struct {
	Path    string `json:"path"`
	Timeout int    `json:"timeout"`
}

type Build struct {
	Dockerfile string   `json:"dockerfile,omitempty"`
	Secrets    []string `json:"secrets"`
}

type Queue struct {
	Endpoint string `json:"endpoint"`
}

type Function struct {
	Name        string `json:"name"`
	Cron        string `json:"cron,omitempty"`
	TZ          string `json:"tz,omitempty"`
	Event       string `json:"event,omitempty"`
	Graph       string `json:"graph"`
	Concurrency int    `json:"concurrency,omitempty"`
	Retries     int    `json:"retries"`
}

type Worker struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Database string `json:"database"`
}

const (
	WorkerPooled = "pooled"
	WorkerDirect = "direct"
)

const (
	MaxWorkers              = 10
	WorkerDirectConnections = 3
)

func (m Manifest) DirectWorkers() bool {
	for _, w := range m.Workers {
		if w.Database == WorkerDirect {
			return true
		}
	}
	return false
}

type Webhook struct {
	Name        string             `json:"name"`
	Preset      string             `json:"preset"`
	Secret      string             `json:"secret,omitempty"`
	Handler     string             `json:"handler"`
	IPAllowlist []string           `json:"ip_allowlist"`
	HMAC        *webhook.Preset    `json:"hmac,omitempty"`
	Handshake   *webhook.Handshake `json:"handshake,omitempty"`
}

type Inbox struct {
	Handler   string   `json:"handler"`
	AllowFrom []string `json:"allow_from"`
}

const (
	CustomerIdentityNone = "none"
	CustomerIdentityApp  = "app"
	CustomerIdentityOrg  = "org"
)

const (
	DatabaseRoleOwner      = "owner"
	DatabaseRoleRestricted = "restricted"
)

func (m Manifest) AcceptsCallers() ([]string, bool) {
	if m.AcceptedCallers == nil {
		return []string{}, false
	}
	return orEmpty(*m.AcceptedCallers), true
}

func (m Manifest) Restricted() bool { return m.DatabaseRole == DatabaseRoleRestricted }

const NetworkPublic = "public"

type Static struct {
	Dir  string `json:"dir"`
	Path string `json:"path"`
}

type Previews struct {
	Database string `json:"database"`
	TTLDays  int    `json:"ttl_days"`
}

type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Code    string `json:"code"`
}

func (p Problem) String() string { return p.Path + ": " + p.Message }

type Problems []Problem

func (ps Problems) Error() string {
	parts := make([]string, len(ps))
	for i, p := range ps {
		parts[i] = p.String()
	}
	return "whisk.yaml has " + strconv.Itoa(len(ps)) + " problem(s): " + strings.Join(parts, "; ")
}

func (ps Problems) Code() string {
	if len(ps) == 0 {
		return ""
	}
	first := ps[0].Code
	for _, p := range ps {
		if p.Code != first {
			return "MANIFEST_INVALID"
		}
	}
	return first
}

var ReservedEnvNames = map[string]bool{"PORT": true, "DATABASE_URL": true, "SENTRY_DSN": true, "TZ": true}

var (
	compiledSchema = mustCompile("whisk.schema.json", contract.ManifestSchema)
	printer        = message.NewPrinter(language.English)
	knownKeys      = topLevelKeys()
	reFunctionPath = regexp.MustCompile(`^/functions/\d+$`)
	reWebhookPath  = regexp.MustCompile(`^/webhooks/\d+$`)
)

func Schema() *jsonschema.Schema { return compiledSchema }

func Parse(src []byte) (Manifest, error) {
	var raw any
	if err := yaml.Unmarshal(src, &raw); err != nil {
		return Manifest{}, Problems{{Path: "", Message: "does not parse as YAML: " + err.Error(), Code: "MANIFEST_INVALID"}}
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return Manifest{}, Problems{{Path: "", Message: "the file must be a YAML mapping with whisk: 1 and name:", Code: "MANIFEST_INVALID"}}
	}
	if ps := checkVersion(obj); ps != nil {
		return Manifest{}, ps
	}
	obj = withFlagDays(obj)
	if ps := validateSchema(obj); ps != nil {
		return Manifest{}, ps
	}
	m, err := decode(withRawDefaults(obj))
	if err != nil {
		return Manifest{}, Problems{{Path: "", Message: err.Error(), Code: "MANIFEST_INVALID"}}
	}
	m = withDefaults(m)
	if ps := checkRules(m); ps != nil {
		return Manifest{}, ps
	}
	return m, nil
}

func checkVersion(obj map[string]any) Problems {
	v, present := obj["whisk"]
	if !present {
		return Problems{{Path: "/whisk", Message: "required; set whisk: 1", Code: "MANIFEST_INVALID"}}
	}
	n, ok := v.(int)
	if !ok || n != contract.Version {
		return Problems{{Path: "/whisk", Message: fmt.Sprintf("declares conventions version %v; this contract serves version %d", v, contract.Version), Code: "CONVENTIONS_VERSION_UNSUPPORTED"}}
	}
	return nil
}

func mustCompile(name string, src []byte) *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(src))
	if err != nil {
		panic(name + ": " + err.Error())
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(name, doc); err != nil {
		panic(name + ": " + err.Error())
	}
	return c.MustCompile(name)
}

func validateSchema(obj map[string]any) Problems {
	err := compiledSchema.Validate(obj)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	ok := errors.As(err, &ve)
	if !ok {
		return Problems{{Path: "", Message: err.Error(), Code: "MANIFEST_INVALID"}}
	}
	return flatten(ve, obj)
}

func explainConditional(path string, obj map[string]any, fallback string) string {
	switch {
	case reFunctionPath.MatchString(path):
		return "needs exactly one of cron or event"
	case reWebhookPath.MatchString(path):
		w := at(obj, path)
		preset, _ := w["preset"].(string)
		_, hasSecret := w["secret"]
		_, hasHMAC := w["hmac"]
		switch {
		case preset == webhook.PresetToken && hasSecret:
			return "a token webhook has no signing secret; remove secret"
		case preset == webhook.PresetHMAC && !hasHMAC:
			return "preset hmac needs its settings under hmac (header, algorithm, encoding, payload)"
		case preset != webhook.PresetHMAC && hasHMAC:
			return "hmac settings only apply to preset hmac"
		case preset != webhook.PresetToken && !hasSecret:
			return "secret is required: the name of the secret holding the signing secret"
		}
	}
	return fallback
}

func at(obj map[string]any, path string) map[string]any {
	segs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(segs) != 2 {
		return nil
	}
	list, _ := obj[segs[0]].([]any)
	i, err := strconv.Atoi(segs[1])
	if err != nil || i < 0 || i >= len(list) {
		return nil
	}
	m, _ := list[i].(map[string]any)
	return m
}

func flatten(ve *jsonschema.ValidationError, obj map[string]any) Problems {
	var out Problems
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		path := "/" + strings.Join(e.InstanceLocation, "/")
		if path == "/" {
			path = ""
		}
		switch k := e.ErrorKind.(type) {
		case *kind.AdditionalProperties:
			for _, key := range k.Properties {
				p := Problem{Path: path + "/" + key, Message: "unknown key " + key, Code: "MANIFEST_UNKNOWN_KEY"}
				if s := nearest(key, siblingKeys(path)); s != "" {
					p.Message += "; did you mean " + s
				}
				out = append(out, p)
			}
		case *kind.OneOf, *kind.Not:
			out = append(out, Problem{Path: path, Message: explainConditional(path, obj, e.ErrorKind.LocalizedString(printer)), Code: "MANIFEST_INVALID"})
		default:
			out = append(out, Problem{Path: path, Message: e.ErrorKind.LocalizedString(printer), Code: "MANIFEST_INVALID"})
		}
	}
	walk(ve)
	return dedupe(out)
}

func dedupe(ps Problems) Problems {
	seen := map[string]bool{}
	var out Problems
	for _, p := range ps {
		key := p.Path + "\x00" + p.Message
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func siblingKeys(path string) []string {
	if path == "" {
		return knownKeys
	}
	var s map[string]any
	_ = json.Unmarshal(contract.ManifestSchema, &s)
	node := s
	for _, seg := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if _, err := strconv.Atoi(seg); err == nil {
			node = resolveRef(s, node["items"])
			continue
		}
		props, _ := node["properties"].(map[string]any)
		node = resolveRef(s, props[seg])
		if node == nil {
			return nil
		}
	}
	props, _ := node["properties"].(map[string]any)
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func resolveRef(root map[string]any, v any) map[string]any {
	node, _ := v.(map[string]any)
	ref, _ := node["$ref"].(string)
	if !strings.HasPrefix(ref, "#/$defs/") {
		return node
	}
	defs, _ := root["$defs"].(map[string]any)
	target, _ := defs[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
	return target
}

func topLevelKeys() []string {
	var s struct {
		Properties map[string]any `json:"properties"`
	}
	_ = json.Unmarshal(contract.ManifestSchema, &s)
	keys := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func nearest(k string, known []string) string {
	best, bestD := "", 3
	for _, c := range known {
		if d := levenshtein(k, c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func withFlagKinds(in map[string]Flag) map[string]Flag {
	out := make(map[string]Flag, len(in))
	for name, f := range in {
		if f.Kind == "" {
			f.Kind = FlagRelease
		}
		out[name] = f
	}
	return out
}

func withFlagDays(obj map[string]any) map[string]any {
	flags, _ := obj["flags"].(map[string]any)
	if len(flags) == 0 {
		return obj
	}
	out := make(map[string]any, len(obj))
	for k, v := range obj {
		out[k] = v
	}
	fixed := make(map[string]any, len(flags))
	for name, f := range flags {
		fm, ok := f.(map[string]any)
		if !ok {
			fixed[name] = f
			continue
		}
		c := make(map[string]any, len(fm))
		for k, v := range fm {
			c[k] = v
		}
		if t, ok := c["remove_by"].(time.Time); ok {
			c["remove_by"] = t.UTC().Format(time.DateOnly)
		}
		fixed[name] = c
	}
	out["flags"] = fixed
	return out
}

func withRawDefaults(obj map[string]any) map[string]any {
	fns, _ := obj["functions"].([]any)
	if len(fns) == 0 {
		return obj
	}
	out := make(map[string]any, len(obj))
	for k, v := range obj {
		out[k] = v
	}
	filled := make([]any, len(fns))
	for i, f := range fns {
		fm, _ := f.(map[string]any)
		c := make(map[string]any, len(fm)+1)
		for k, v := range fm {
			c[k] = v
		}
		if _, ok := c["retries"]; !ok {
			c["retries"] = 3
		}
		filled[i] = c
	}
	out["functions"] = filled
	return out
}

var ignoredKeys = []string{"promoted"}

func decode(obj map[string]any) (Manifest, error) {
	kept := make(map[string]any, len(obj))
	for k, v := range obj {
		if !slices.Contains(ignoredKeys, k) {
			kept[k] = v
		}
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func withDefaults(m Manifest) Manifest {
	m.Title, m.Description, m.Category = strings.TrimSpace(m.Title), strings.TrimSpace(m.Description), strings.TrimSpace(m.Category)
	m.Routes.Public = orEmpty(m.Routes.Public)
	m.Routes.Challenge = orEmpty(m.Routes.Challenge)
	m.Routes.CSRFOff = orEmpty(m.Routes.CSRFOff)
	m.Routes.Apps = orEmpty(m.Routes.Apps)
	if m.Egress == "" {
		m.Egress = EgressOpen
	}
	if m.Routes.Headers == nil {
		m.Routes.Headers = map[string]string{}
	}
	m.Flags = withFlagKinds(m.Flags)
	if m.Health.Path == "" {
		m.Health.Path = "/health"
	}
	if m.Health.Timeout == 0 {
		m.Health.Timeout = 90
	}
	if m.Database == "" {
		m.Database = "app"
	}
	if m.DatabaseRole == "" {
		m.DatabaseRole = DatabaseRoleOwner
	}
	m.Build.Secrets = orEmpty(m.Build.Secrets)
	m.Secrets = orEmpty(m.Secrets)
	if m.Env == nil {
		m.Env = map[string]string{}
	}
	if m.Queue.Endpoint == "" {
		m.Queue.Endpoint = "/.whisk/inngest"
	}
	if m.Functions == nil {
		m.Functions = []Function{}
	}
	if m.Webhooks == nil {
		m.Webhooks = []Webhook{}
	}
	m.Extensions = append([]string{}, m.Extensions...)
	if m.Workers == nil {
		m.Workers = []Worker{}
	}
	for i := range m.Workers {
		if m.Workers[i].Database == "" {
			m.Workers[i].Database = WorkerPooled
		}
	}
	for i := range m.Webhooks {
		m.Webhooks[i].IPAllowlist = orEmpty(m.Webhooks[i].IPAllowlist)
	}
	if m.Inbox != nil {
		m.Inbox.AllowFrom = orEmpty(m.Inbox.AllowFrom)
	}
	if m.Static == nil {
		m.Static = []Static{}
	}
	if m.Redirects == nil {
		m.Redirects = []redirects.Rule{}
	}
	m.Calls = orEmpty(m.Calls)
	if m.AcceptedCallers != nil {
		list := orEmpty(*m.AcceptedCallers)
		m.AcceptedCallers = &list
	}
	conns := make(map[string]connect.Connection, len(m.Connections))
	for name, c := range m.Connections {
		conns[name] = c.WithDefaults()
	}
	m.Connections = conns
	if m.CustomerIdentity == "" {
		m.CustomerIdentity = CustomerIdentityNone
	}
	if m.SignIn != nil {
		in := *m.SignIn
		if in.Font == "" {
			in.Font = FontWhisk
		}
		if in.Corners == "" {
			in.Corners = CornersRounded
		}
		m.SignIn = &in
	}
	if m.Previews.Database == "" {
		m.Previews.Database = "empty"
	}
	if m.Previews.TTLDays == 0 {
		m.Previews.TTLDays = 3
	}
	return m
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func samePath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.ContainsAny(p, "\\ \t\r\n#") &&
		!strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func checkMCP(m Manifest) Problems {
	if m.MCP == nil {
		return nil
	}
	p := m.MCP.Path
	bad := func(msg string) Problems {
		return Problems{{Path: "/mcp/path", Message: p + " " + msg, Code: "MANIFEST_INVALID"}}
	}
	switch {
	case !samePath(p) || strings.ContainsAny(p, "?*"):
		return bad("must be a path on the app's own address, starting with a single /, with no query and no *")
	case contains(m.Routes.Public, p) || contains(m.Routes.Public, strings.TrimSuffix(p, "/")):
		return bad("is listed under routes.public; the MCP server is never public, so take it out")
	case routes.MatchAny(m.Routes.Apps, p) || contains(m.ServiceRoutes(), p):
		return bad("is a route only the platform or other apps reach; serve the MCP server at its own path")
	case strings.HasPrefix(p, "/.whisk/") || strings.HasPrefix(p, "/.well-known/"):
		return bad("is reserved by the platform; serve the MCP server at a path of the app's own, such as /mcp")
	}
	return nil
}

func checkNative(m Manifest) Problems {
	if m.Native == nil {
		return nil
	}
	n := *m.Native
	return slices.Concat(
		nativeListed(n),
		nativeEach("redirect_uris", n.RedirectURIs, nativeauth.ValidRedirectURI,
			" must be https (a universal or app link), http on 127.0.0.1 or [::1], or a scheme named for a reverse domain such as com.example.jobs:/signed-in, with no fragment"),
		nativeEach("origins", n.Origins, nativeauth.ValidOrigin,
			" must be a web view's origin with no path, such as capacitor://localhost, tauri://localhost or http://tauri.localhost"),
		nativeEach("apple_apps", n.AppleApps, nativeauth.ValidAppleApp,
			" must be an app ID: the 10-character team ID, a dot and the bundle ID, such as ABCDE12345.com.example.jobs"),
		nativeAndroid(n.AndroidApps),
	)
}

type nativeCount struct {
	key string
	n   int
}

func nativeListed(n Native) Problems {
	counts := []nativeCount{{"redirect_uris", len(n.RedirectURIs)}, {"origins", len(n.Origins)}, {"apple_apps", len(n.AppleApps)}, {"android_apps", len(n.AndroidApps)}}
	named := slices.ContainsFunc(counts, func(c nativeCount) bool { return c.n > 0 })
	over := slices.Collect(func(yield func(Problem) bool) {
		for _, c := range counts {
			if c.n > nativeauth.MaxListed && !yield(Problem{Path: "/native/" + c.key, Message: "name at most ten", Code: "MANIFEST_INVALID"}) {
				return
			}
		}
	})
	none := map[bool]Problems{false: {{Path: "/native", Message: "name redirect_uris, origins, apple_apps or android_apps", Code: "MANIFEST_INVALID"}}}[named]
	return slices.Concat(none, over)
}

func nativeEach(key string, values []string, valid func(string) bool, rule string) Problems {
	return slices.Collect(func(yield func(Problem) bool) {
		for i, v := range values {
			if !valid(v) && !yield(Problem{Path: fmt.Sprintf("/native/%s/%d", key, i), Code: "MANIFEST_INVALID", Message: v + rule}) {
				return
			}
		}
	})
}

func nativeAndroid(apps []nativeauth.AndroidApp) Problems {
	return slices.Collect(func(yield func(Problem) bool) {
		for i, a := range apps {
			base := fmt.Sprintf("/native/android_apps/%d", i)
			bad := slices.Concat(
				map[bool]Problems{false: {{Path: base + "/package", Code: "MANIFEST_INVALID", Message: a.Package + " must be an Android package name such as com.example.jobs"}}}[nativeauth.ValidAndroidPackage(a.Package)],
				map[bool]Problems{true: {{Path: base + "/sha256", Code: "MANIFEST_INVALID", Message: "name one to ten signing certificate fingerprints"}}}[len(a.Fingerprints) == 0 || len(a.Fingerprints) > nativeauth.MaxListed],
				nativeEach(fmt.Sprintf("android_apps/%d/sha256", i), a.Fingerprints, nativeauth.ValidFingerprint, " must be a SHA-256 fingerprint as keytool or the Play Console prints it, 32 hex pairs split by colons"),
			)
			for _, p := range bad {
				if !yield(p) {
					return
				}
			}
		}
	})
}

func checkWorkers(m Manifest) Problems {
	var ps Problems
	add := func(path, msg string) { ps = append(ps, Problem{Path: path, Message: msg, Code: "MANIFEST_INVALID"}) }
	seen := map[string]int{}
	for i, w := range m.Workers {
		if j, dup := seen[w.Name]; dup {
			add(fmt.Sprintf("/workers/%d/name", i), fmt.Sprintf("duplicate worker name %s (also /workers/%d)", w.Name, j))
		}
		seen[w.Name] = i
		if w.Database == WorkerDirect && m.Database == "none" {
			add(fmt.Sprintf("/workers/%d/database", i), "database: direct needs the app's database; declare database: app or shared:<name>, or use pooled")
		}
	}
	return ps
}

func checkRules(m Manifest) Problems {
	var ps Problems
	for _, rule := range manifestRules {
		ps = append(ps, rule(m)...)
	}
	if len(ps) == 0 {
		return nil
	}
	return dedupe(ps)
}

var manifestRules = []func(Manifest) Problems{
	checkChallengeRoutes, checkDeviceHeader, checkSecretNames, checkAppRoutes, checkAdmin, checkSignIn, checkMCP, checkNative, checkKV, checkExtensions,
	checkWorkers, checkBuildSecretNames, checkEnvNames, checkFunctions, checkRestricted,
	checkWebhooks, checkConnections, checkInbox, checkCallers, checkRedirects, checkFlags,
}

func invalid(path, msg string) Problem {
	return Problem{Path: path, Message: msg, Code: "MANIFEST_INVALID"}
}

func problemsAt[T any](items []T, path func(int) string, why func(T) string) Problems {
	var ps Problems
	for i, it := range items {
		if msg := why(it); msg != "" {
			ps = append(ps, invalid(path(i), msg))
		}
	}
	return ps
}

func indexed(prefix string) func(int) string {
	return func(i int) string { return fmt.Sprintf("%s/%d", prefix, i) }
}

func checkChallengeRoutes(m Manifest) Problems {
	return problemsAt(m.Routes.Challenge, indexed("/routes/challenge"), func(r string) string {
		if routes.MatchAny(m.Routes.Public, r) || contains(m.Routes.Public, r) {
			return ""
		}
		return r + " is not a public route; challenge routes must also be listed under routes.public"
	})
}

var notDeviceHeaders = []string{"accept", "accept-encoding", "accept-language", "connection", "content-length", "content-type",
	"cookie", "host", "origin", "referer", "user-agent", "x-real-ip"}

func checkDeviceHeader(m Manifest) Problems {
	h := strings.ToLower(m.Routes.DeviceHeader)
	switch {
	case h == "":
		return nil
	case strings.HasPrefix(h, "x-whisk-") || strings.HasPrefix(h, "x-forwarded-") || slices.Contains(notDeviceHeaders, h):
		return Problems{invalid("/routes/device_header", m.Routes.DeviceHeader+" is sent by every client or set by the platform, so it cannot tell installs apart; name the header your app's own clients send, such as X-Device-Id")}
	}
	return nil
}

func checkSecretNames(m Manifest) Problems {
	return problemsAt(m.Secrets, indexed("/secrets"), reservedName)
}

func checkAppRoutes(m Manifest) Problems {
	return problemsAt(m.Routes.Apps, indexed("/routes/apps"), func(r string) string {
		if routes.MatchAny(m.Routes.Public, r) || contains(m.Routes.Public, r) {
			return r + " is also a public route; a route only apps may call cannot be public"
		}
		return ""
	})
}

func checkAdmin(m Manifest) Problems {
	if m.Admin == nil {
		return nil
	}
	var ps Problems
	if !samePath(m.Admin.Path) {
		ps = append(ps, invalid("/admin/path", m.Admin.Path+" must be a path on the app's own address, starting with a single /"))
	}
	if m.Admin.Edit != "" && (!samePath(m.Admin.Edit) || strings.Count(m.Admin.Edit, "{path}") != 1) {
		ps = append(ps, invalid("/admin/edit", m.Admin.Edit+" must be a path on the app's own address, starting with a single /, with {path} once where the page's path goes"))
	}
	if m.Admin.Setup != "" && !samePath(m.Admin.Setup) {
		ps = append(ps, invalid("/admin/setup", m.Admin.Setup+" must be a path on the app's own address, starting with a single /"))
	}
	return ps
}

func checkSignIn(m Manifest) Problems {
	if m.SignIn == nil {
		return nil
	}
	var ps Problems
	if m.CustomerIdentity != CustomerIdentityApp {
		ps = append(ps, invalid("/sign_in", "styles the sign-in of an app with customers of its own; set customer_identity: app, or remove sign_in"))
	}
	if m.SignIn.Logo != "" && m.SignIn.LogoPath() == "" {
		ps = append(ps, invalid("/sign_in/logo", m.SignIn.Logo+" must be a path in the repository, such as brand/logo.png"))
	}
	return ps
}

var AllowedExtensions = []string{"vector", "pg_trgm"}

func (m Manifest) NeedsPromoted() bool { return len(m.Workers) > 0 }

func (m Manifest) KeepsKVKeys() bool { return m.KV && m.KVEvict != nil && !*m.KVEvict }

func checkExtensions(m Manifest) Problems {
	if len(m.Extensions) > 0 && m.Database == "none" {
		return Problems{invalid("/extensions", "extensions are turned on in the app's database, so the app needs one: remove database: none or the extensions")}
	}
	return nil
}

func checkKV(m Manifest) Problems {
	if m.KVEvict != nil && !m.KV {
		return Problems{invalid("/kv_evict", "kv_evict says how the app's cache makes room, so it needs kv: true as well")}
	}
	return nil
}

func checkBuildSecretNames(m Manifest) Problems {
	return problemsAt(m.Build.Secrets, indexed("/build/secrets"), reservedName)
}

func checkEnvNames(m Manifest) Problems {
	keys := sortedKeys(m.Env)
	return problemsAt(keys, func(i int) string { return "/env/" + keys[i] }, reservedName)
}

func duplicates[T any](items []T, name func(T) string, prefix, what string) Problems {
	var ps Problems
	seen := map[string]int{}
	for i, it := range items {
		n := name(it)
		if j, dup := seen[n]; dup {
			ps = append(ps, invalid(fmt.Sprintf("%s/%d/name", prefix, i), fmt.Sprintf("duplicate %s name %s (also %s/%d)", what, n, prefix, j)))
		}
		seen[n] = i
	}
	return ps
}

func checkFunctions(m Manifest) Problems {
	ps := duplicates(m.Functions, func(f Function) string { return f.Name }, "/functions", "function")
	for i, f := range m.Functions {
		if f.Cron != "" {
			if err := CheckCron(f.Cron); err != nil {
				ps = append(ps, invalid(fmt.Sprintf("/functions/%d/cron", i), err.Error()))
			}
		}
		if f.TZ == "" {
			continue
		}
		if _, err := time.LoadLocation(f.TZ); err != nil {
			ps = append(ps, invalid(fmt.Sprintf("/functions/%d/tz", i), f.TZ+" is not a known IANA time zone"))
		}
		if f.Cron == "" {
			ps = append(ps, invalid(fmt.Sprintf("/functions/%d/tz", i), "tz only applies to cron functions"))
		}
	}
	return ps
}

func checkRestricted(m Manifest) Problems {
	if !m.Restricted() {
		return nil
	}
	var ps Problems
	if m.Database == "none" {
		ps = append(ps, invalid("/database_role", "database_role: restricted needs a database; remove it or declare database: app or shared:<name>"))
	}
	if m.Migrate == "" {
		ps = append(ps, invalid("/database_role", "database_role: restricted needs a migrate command: only the migrate step connects as the owner that can create and change tables"))
	}
	return ps
}

func checkWebhooks(m Manifest) Problems {
	presets := webhook.Presets()
	ps := duplicates(m.Webhooks, func(w Webhook) string { return w.Name }, "/webhooks", "webhook")
	for i, w := range m.Webhooks {
		if _, known := presets[w.Preset]; !known {
			ps = append(ps, invalid(fmt.Sprintf("/webhooks/%d/preset", i), w.Preset+" is not a known preset; see webhook-presets.yaml"))
		}
		if w.Secret != "" && !contains(m.Secrets, w.Secret) {
			ps = append(ps, invalid(fmt.Sprintf("/webhooks/%d/secret", i), w.Secret+" is not listed under secrets"))
		}
		if w.HMAC != nil {
			if err := w.HMAC.Check(); err != nil {
				ps = append(ps, invalid(fmt.Sprintf("/webhooks/%d/hmac", i), err.Error()))
			}
		}
	}
	return ps
}

func proposalProblems(live Manifest, name string, found Problems) Problems {
	if _, declared := live.Connections[name]; declared {
		return Problems{{Path: "/name", Message: name + " is declared in whisk.yaml; the declared connection is the one the app uses", Code: "CONNECTION_DECLARED"}}
	}
	return slices.Collect(func(yield func(Problem) bool) {
		for _, p := range found {
			if !yield(Problem{Path: strings.TrimPrefix(p.Path, "/connections/"+name), Message: p.Message, Code: p.Code}) {
				return
			}
		}
	})
}

func checkConnections(m Manifest) Problems {
	held := map[string]string{}
	for i, n := range m.Secrets {
		held[n] = fmt.Sprintf("/secrets/%d", i)
	}
	for i, n := range m.Build.Secrets {
		held[n] = fmt.Sprintf("/build/secrets/%d", i)
	}
	var ps Problems
	for _, name := range sortedConnections(m.Connections) {
		base := "/connections/" + name
		if !connect.Name.MatchString(name) {
			ps = append(ps, invalid(base, name+" is not a connection name: lower case letters, digits and _ , starting with a letter, up to 30"))
		}
		found, secrets := connect.Check(m.Connections[name])
		for _, p := range found {
			ps = append(ps, invalid(base+p.Path, p.Message))
		}
		for _, n := range secrets {
			if msg := reservedName(n); msg != "" {
				ps = append(ps, invalid(base+"/auth", msg))
			}
			if where, ok := held[n]; ok {
				ps = append(ps, invalid(base+"/auth", fmt.Sprintf("%s is also listed at %s, which would give the app the value; a connection's keys stay with Whisk, so remove it there", n, where)))
			}
		}
	}
	return ps
}

func checkFlags(m Manifest) Problems {
	var ps Problems
	for _, name := range slices.Sorted(maps.Keys(m.Flags)) {
		f := m.Flags[name]
		if f.RemoveBy == "" {
			continue
		}
		path := "/flags/" + name + "/remove_by"
		if f.Kind != FlagRelease {
			ps = append(ps, invalid(path, "only a release flag has a remove_by; a "+f.Kind+" flag stays, so remove remove_by"))
			continue
		}
		if _, err := time.Parse(time.DateOnly, f.RemoveBy); err != nil {
			ps = append(ps, invalid(path, f.RemoveBy+" is not a day of the calendar; write it as YYYY-MM-DD"))
		}
	}
	return ps
}

func checkInbox(m Manifest) Problems {
	if m.Inbox == nil {
		return nil
	}
	var ps Problems
	clash := -1
	for i, w := range m.Webhooks {
		if w.Name == InboxSource {
			clash = i
		}
	}
	if clash >= 0 {
		ps = append(ps, invalid(fmt.Sprintf("/webhooks/%d/name", clash), "the webhook name inbox is the inbox's own while inbox: is declared; rename the source"))
	}
	if m.Inbox.Handler == m.Queue.Endpoint {
		ps = append(ps, invalid("/inbox/handler", "the inbox handler cannot be the queue endpoint"))
	}
	return ps
}

func checkCallers(m Manifest) Problems {
	if accepted, _ := m.AcceptsCallers(); contains(accepted, m.Name) {
		return Problems{invalid(fmt.Sprintf("/accepted_callers/%d", index(accepted, m.Name)), m.Name+" is this app; an app always accepts its own calls, so remove it")}
	}
	return nil
}

func checkRedirects(m Manifest) Problems {
	var ps Problems
	for _, p := range redirects.Check(m.Redirects) {
		ps = append(ps, invalid(fmt.Sprintf("/redirects/%d/%s", p.Index, p.Field), p.Message))
	}
	return ps
}

func sortedConnections(m map[string]connect.Connection) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func ConnectionSecrets(m Manifest) []string {
	seen := map[string]bool{}
	var out []string
	for _, name := range sortedConnections(m.Connections) {
		for _, n := range connect.Secrets(m.Connections[name]) {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (m Manifest) WithFile(src []byte) (Manifest, []string) {
	parsed, bad := redirects.ParseFile(src)
	var out []string
	for _, p := range bad {
		out = append(out, fmt.Sprintf("%s %s", m.RedirectsFile, p))
	}
	if len(out) > 0 {
		return m, out
	}
	all := append(append([]redirects.Rule{}, m.Redirects...), parsed.Rules...)
	for _, p := range redirects.Check(all) {
		if i := p.Index - len(m.Redirects); i >= 0 && i < len(parsed.Lines) {
			out = append(out, fmt.Sprintf("%s line %d: %s %s", m.RedirectsFile, parsed.Lines[i], p.Field, p.Message))
		} else {
			out = append(out, fmt.Sprintf("redirects[%d].%s: %s", p.Index, p.Field, p.Message))
		}
	}
	m.Redirects = all
	return m, out
}

func (m Manifest) IsApps(path string) bool { return routes.MatchAny(m.Routes.Apps, path) }

func CheckSecretProposal(live Manifest, name, label string, connectionKeys []string) Problems {
	return slices.Concat(
		problemsAt([]string{name}, func(int) string { return "/name" }, secretNameProblem),
		problemIf(contains(live.Secrets, name), Problem{Path: "/name", Message: name + " is under secrets in whisk.yaml, so the app already receives it", Code: "SECRET_DECLARED"}),
		problemIf(contains(connectionKeys, name), invalid("/name", name+" is a key a connection's recipe reads; the broker keeps it from the app")),
		problemIf(strings.TrimSpace(label) == "" || len([]rune(label)) > MostSecretLabel, invalid("/label", fmt.Sprintf("a label of 1 to %d characters says what the person should enter", MostSecretLabel))),
	)
}

const MostSecretLabel = 80

var secretName = names.SecretName

func problemIf(bad bool, p Problem) Problems {
	if bad {
		return Problems{p}
	}
	return nil
}

func secretNameProblem(n string) string {
	if !secretName.MatchString(n) {
		return n + " is not a secret name: capital letters, digits and _, starting with a letter, 2 to 64 long"
	}
	return reservedName(n)
}

func reservedName(n string) string {
	switch {
	case strings.HasPrefix(n, "WHISK_"):
		return n + " begins with WHISK_, which is reserved for the platform"
	case ReservedEnvNames[n]:
		return n + " is set by the platform and cannot be declared"
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func index(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

const InboxSource = "inbox"

func (m Manifest) ServiceRoutes() []string {
	out := []string{m.Queue.Endpoint}
	for _, w := range m.Webhooks {
		out = append(out, w.Handler)
	}
	if m.Inbox != nil {
		out = append(out, m.Inbox.Handler)
	}
	return out
}

func (m Manifest) IsPublic(path string) bool { return routes.MatchAny(m.Routes.Public, path) }

func (m Manifest) IsService(path string) bool {
	return contains(m.ServiceRoutes(), strings.TrimSuffix(path, "/")) || contains(m.ServiceRoutes(), path)
}

func (m Manifest) NeedsChallenge(path string) bool { return routes.MatchAny(m.Routes.Challenge, path) }

func (m Manifest) CSRFExempt(path string) bool { return routes.MatchAny(m.Routes.CSRFOff, path) }

func (m Manifest) FunctionByName(name string) (Function, bool) {
	for _, f := range m.Functions {
		if f.Name == name {
			return f, true
		}
	}
	return Function{}, false
}

func (m Manifest) WebhookByName(name string) (Webhook, bool) {
	for _, w := range m.Webhooks {
		if w.Name == name {
			return w, true
		}
	}
	return Webhook{}, false
}
