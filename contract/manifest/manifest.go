package manifest

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/connect"
	"github.com/whisk-run/contract/names"
	"github.com/whisk-run/contract/nativeauth"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/redirects"
	"github.com/whisk-run/contract/routes"
	"github.com/whisk-run/contract/webhook"
)

var AllowedExtensions = []string{"vector", "pg_trgm"}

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
	parts := over.Map(ps, Problem.String)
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
	knownKeys      = topLevelKeys()
	reFunctionPath = regexp.MustCompile(`^/functions/\d+$`)
	reWebhookPath  = regexp.MustCompile(`^/webhooks/\d+$`)
)

func Schema() *jsonschema.Schema { return compiledSchema }

func versioned(raw any) (map[string]any, Problems) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, Problems{{Path: "", Message: "the file must be a YAML mapping with whisk: 1 and name:", Code: "MANIFEST_INVALID"}}
	}
	return obj, checkVersion(obj)
}

func refused(message string) Problems {
	return Problems{{Path: "", Message: message, Code: "MANIFEST_INVALID"}}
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

func leaves(e *jsonschema.ValidationError) []*jsonschema.ValidationError {
	if len(e.Causes) > 0 {
		return slices.Concat(over.Map(e.Causes, leaves)...)
	}
	return []*jsonschema.ValidationError{e}
}

func problemsIn(found []*jsonschema.ValidationError, said []string, obj map[string]any) Problems {
	return dedupe(slices.Concat(over.MapAt(found, func(i int, e *jsonschema.ValidationError) Problems {
		return leafProblems(e, said[i], obj)
	})...))
}

func leafProblems(e *jsonschema.ValidationError, said string, obj map[string]any) Problems {
	path := instancePath(e.InstanceLocation)
	switch k := e.ErrorKind.(type) {
	case *kind.AdditionalProperties:
		return slices.Concat(over.Map(k.Properties, func(key string) Problems { return Problems{unknownKey(path, key)} })...)
	case *kind.OneOf, *kind.Not:
		return Problems{{Path: path, Message: explainConditional(path, obj, said), Code: "MANIFEST_INVALID"}}
	default:
		return Problems{{Path: path, Message: said, Code: "MANIFEST_INVALID"}}
	}
}

func instancePath(location []string) string {
	path := "/" + strings.Join(location, "/")
	if path == "/" {
		return ""
	}
	return path
}

func unknownKey(path, key string) Problem {
	return Problem{Path: path + "/" + key, Message: "unknown key " + key + didYouMean(nearest(key, siblingKeys(path))), Code: "MANIFEST_UNKNOWN_KEY"}
}

func didYouMean(s string) string {
	if s == "" {
		return ""
	}
	return "; did you mean " + s
}

func dedupe(ps Problems) Problems {
	keys := over.Map(ps, func(p Problem) string { return p.Path + "\x00" + p.Message })
	first := maps.Collect(func(yield func(string, int) bool) {
		for i, key := range slices.Backward(keys) {
			if !yield(key, i) {
				return
			}
		}
	})
	kept := over.KeepAt(ps, func(i int, _ Problem) bool { return first[keys[i]] == i })
	return slices.SortedStableFunc(slices.Values(kept), func(a, b Problem) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Message, b.Message)) })
}

type schemaNode struct {
	node map[string]any
	lost bool
}

func siblingKeys(path string) []string {
	if path == "" {
		return knownKeys
	}
	var s map[string]any
	_ = json.Unmarshal(contract.ManifestSchema, &s)
	at := over.Fold(strings.Split(strings.TrimPrefix(path, "/"), "/"), schemaNode{node: s}, func(at schemaNode, seg string) schemaNode {
		return childNode(s, at, seg)
	})
	if at.lost {
		return nil
	}
	props, _ := at.node["properties"].(map[string]any)
	return orEmpty(slices.Sorted(maps.Keys(props)))
}

func childNode(root map[string]any, at schemaNode, seg string) schemaNode {
	if at.lost {
		return at
	}
	if _, err := strconv.Atoi(seg); err == nil {
		return schemaNode{node: resolveRef(root, at.node["items"])}
	}
	props, _ := at.node["properties"].(map[string]any)
	node := resolveRef(root, props[seg])
	return schemaNode{node: node, lost: node == nil}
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
	return orEmpty(slices.Sorted(maps.Keys(s.Properties)))
}

type closest struct {
	key      string
	distance int
}

func nearest(k string, known []string) string {
	return over.Fold(known, closest{distance: 3}, func(best closest, c string) closest {
		if d := levenshtein(k, c); d < best.distance {
			return closest{c, d}
		}
		return best
	}).key
}

func levenshtein(a, b string) int {
	rb := []rune(b)
	first := over.Scan(rb, 0, func(_ int, left int, _ rune) int { return left + 1 })
	last := over.Fold([]rune(a), first, func(prev []int, x rune) []int {
		return over.Scan(rb, prev[0]+1, func(j int, left int, y rune) int {
			return min(prev[j+1]+1, left+1, prev[j]+substitution(x, y))
		})
	})
	return last[len(rb)]
}

func substitution(a, b rune) int {
	if a == b {
		return 0
	}
	return 1
}

func sortedConnections(m map[string]connect.Connection) []string {
	return slices.Sorted(maps.Keys(m))
}

func secretsIn(lists [][]string) []string {
	return slices.Sorted(slices.Values(over.Unique(slices.Concat(lists...))))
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
	return slices.Sorted(maps.Keys(m))
}

const InboxSource = "inbox"

func (m Manifest) ServiceRoutes() []string {
	out := slices.Concat([]string{m.Queue.Endpoint}, over.Map(m.Webhooks, func(w Webhook) string { return w.Handler }))
	if m.Inbox != nil {
		return slices.Concat(out, []string{m.Inbox.Handler})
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
