package manifest

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/connect"
	"github.com/whisk-run/contract/nativeauth"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/redirects"
	"github.com/whisk-run/contract/routes"
	"github.com/whisk-run/contract/webhook"
)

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
	many := slices.Collect(func(yield func(Problem) bool) {
		for _, c := range counts {
			if c.n > nativeauth.MaxListed && !yield(Problem{Path: "/native/" + c.key, Message: "name at most ten", Code: "MANIFEST_INVALID"}) {
				return
			}
		}
	})
	none := map[bool]Problems{false: {{Path: "/native", Message: "name redirect_uris, origins, apple_apps or android_apps", Code: "MANIFEST_INVALID"}}}[named]
	return slices.Concat(none, many)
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

func earlier(names []string) func(int) (int, bool) {
	order := slices.SortedStableFunc(slices.Values(over.MapAt(names, func(i int, _ string) int { return i })),
		func(a, b int) int { return cmp.Compare(names[a], names[b]) })
	before := maps.Collect(func(yield func(int, int) bool) {
		for k := range max(len(order)-1, 0) {
			if names[order[k]] == names[order[k+1]] && !yield(order[k+1], order[k]) {
				return
			}
		}
	})
	return func(i int) (int, bool) {
		j, ok := before[i]
		return j, ok
	}
}

func checkWorkers(m Manifest) Problems {
	seen := earlier(over.Map(m.Workers, func(w Worker) string { return w.Name }))
	return slices.Concat(over.MapAt(m.Workers, func(i int, w Worker) Problems {
		j, dup := seen(i)
		return slices.Concat(
			problemIf(dup, invalid(fmt.Sprintf("/workers/%d/name", i), fmt.Sprintf("duplicate worker name %s (also /workers/%d)", w.Name, j))),
			problemIf(w.Database == WorkerDirect && m.Database == "none", invalid(fmt.Sprintf("/workers/%d/database", i), "database: direct needs the app's database; declare database: app or shared:<name>, or use pooled")),
		)
	})...)
}

type lookedUp struct {
	unknownZones []string
	connections  map[string]checkedConnection
	redirects    []redirects.Problem
}

type checkedConnection struct {
	found   []connect.Problem
	secrets []string
}

func checkRules(m Manifest, looked lookedUp) Problems {
	ps := slices.Concat(
		checkChallengeRoutes(m), checkDeviceHeader(m), checkSecretNames(m), checkAppRoutes(m), checkAdmin(m), checkSignIn(m), checkMCP(m), checkNative(m), checkKV(m), checkExtensions(m),
		checkWorkers(m), checkBuildSecretNames(m), checkEnvNames(m), checkFunctions(m, looked.unknownZones), checkRestricted(m),
		checkWebhooks(m), checkConnections(m, looked.connections), checkInbox(m), checkCallers(m), checkRedirects(looked.redirects), checkFlags(m),
	)
	if len(ps) == 0 {
		return nil
	}
	return dedupe(ps)
}

func invalid(path, msg string) Problem {
	return Problem{Path: path, Message: msg, Code: "MANIFEST_INVALID"}
}

func problemsAt[T any](items []T, path func(int) string, why func(T) string) Problems {
	return slices.Concat(over.MapAt(items, func(i int, it T) Problems {
		msg := why(it)
		if msg == "" {
			return nil
		}
		return Problems{invalid(path(i), msg)}
	})...)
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
	a := *m.Admin
	return slices.Concat(
		problemIf(!samePath(a.Path), invalid("/admin/path", a.Path+" must be a path on the app's own address, starting with a single /")),
		problemIf(a.Edit != "" && (!samePath(a.Edit) || strings.Count(a.Edit, "{path}") != 1), invalid("/admin/edit", a.Edit+" must be a path on the app's own address, starting with a single /, with {path} once where the page's path goes")),
		problemIf(a.Setup != "" && !samePath(a.Setup), invalid("/admin/setup", a.Setup+" must be a path on the app's own address, starting with a single /")),
	)
}

func checkSignIn(m Manifest) Problems {
	if m.SignIn == nil {
		return nil
	}
	return slices.Concat(
		problemIf(m.CustomerIdentity != CustomerIdentityApp, invalid("/sign_in", "styles the sign-in of an app with customers of its own; set customer_identity: app, or remove sign_in")),
		problemIf(m.SignIn.Logo != "" && m.SignIn.LogoPath() == "", invalid("/sign_in/logo", m.SignIn.Logo+" must be a path in the repository, such as brand/logo.png")),
	)
}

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
	seen := earlier(over.Map(items, name))
	return slices.Concat(over.MapAt(items, func(i int, it T) Problems {
		j, dup := seen(i)
		return problemIf(dup, invalid(fmt.Sprintf("%s/%d/name", prefix, i), fmt.Sprintf("duplicate %s name %s (also %s/%d)", what, name(it), prefix, j)))
	})...)
}

func checkFunctions(m Manifest, unknownZones []string) Problems {
	return slices.Concat(
		duplicates(m.Functions, func(f Function) string { return f.Name }, "/functions", "function"),
		slices.Concat(over.MapAt(m.Functions, func(i int, f Function) Problems { return functionProblems(i, f, unknownZones) })...),
	)
}

func functionProblems(i int, f Function, unknownZones []string) Problems {
	return slices.Concat(cronProblems(i, f.Cron), zoneProblems(i, f, unknownZones))
}

func cronProblems(i int, expr string) Problems {
	if expr == "" {
		return nil
	}
	if err := CheckCron(expr); err != nil {
		return Problems{invalid(fmt.Sprintf("/functions/%d/cron", i), err.Error())}
	}
	return nil
}

func zoneProblems(i int, f Function, unknownZones []string) Problems {
	if f.TZ == "" {
		return nil
	}
	at := fmt.Sprintf("/functions/%d/tz", i)
	return slices.Concat(
		problemIf(slices.Contains(unknownZones, f.TZ), invalid(at, f.TZ+" is not a known IANA time zone")),
		problemIf(f.Cron == "", invalid(at, "tz only applies to cron functions")),
	)
}

func checkRestricted(m Manifest) Problems {
	if !m.Restricted() {
		return nil
	}
	return slices.Concat(
		problemIf(m.Database == "none", invalid("/database_role", "database_role: restricted needs a database; remove it or declare database: app or shared:<name>")),
		problemIf(m.Migrate == "", invalid("/database_role", "database_role: restricted needs a migrate command: only the migrate step connects as the owner that can create and change tables")),
	)
}

func checkWebhooks(m Manifest) Problems {
	presets := webhook.Presets()
	return slices.Concat(
		duplicates(m.Webhooks, func(w Webhook) string { return w.Name }, "/webhooks", "webhook"),
		slices.Concat(over.MapAt(m.Webhooks, func(i int, w Webhook) Problems {
			_, known := presets[w.Preset]
			return slices.Concat(
				problemIf(!known, invalid(fmt.Sprintf("/webhooks/%d/preset", i), w.Preset+" is not a known preset; see webhook-presets.yaml")),
				problemIf(w.Secret != "" && !contains(m.Secrets, w.Secret), invalid(fmt.Sprintf("/webhooks/%d/secret", i), w.Secret+" is not listed under secrets")),
				hmacProblems(i, w.HMAC),
			)
		})...),
	)
}

func hmacProblems(i int, p *webhook.Preset) Problems {
	if p == nil {
		return nil
	}
	if err := p.Check(); err != nil {
		return Problems{invalid(fmt.Sprintf("/webhooks/%d/hmac", i), err.Error())}
	}
	return nil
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

func heldSecrets(m Manifest) map[string]string {
	at := func(prefix string, names []string) []heldSecret {
		return over.MapAt(names, func(i int, n string) heldSecret { return heldSecret{n, fmt.Sprintf("%s/%d", prefix, i)} })
	}
	return over.Table(slices.Concat(at("/secrets", m.Secrets), at("/build/secrets", m.Build.Secrets)),
		func(h heldSecret) (string, string) { return h.name, h.at })
}

type heldSecret struct{ name, at string }

func checkConnections(m Manifest, checked map[string]checkedConnection) Problems {
	held := heldSecrets(m)
	return slices.Concat(over.Map(sortedConnections(m.Connections), func(name string) Problems {
		return connectionProblems(name, checked[name], held)
	})...)
}

func connectionProblems(name string, c checkedConnection, held map[string]string) Problems {
	base := "/connections/" + name
	found, secrets := c.found, c.secrets
	return slices.Concat(
		problemIf(!connect.Name.MatchString(name), invalid(base, name+" is not a connection name: lower case letters, digits and _ , starting with a letter, up to 30")),
		slices.Concat(over.Map(found, func(p connect.Problem) Problems { return Problems{invalid(base+p.Path, p.Message)} })...),
		slices.Concat(over.Map(secrets, func(n string) Problems {
			msg := reservedName(n)
			where, listed := held[n]
			return slices.Concat(
				problemIf(msg != "", invalid(base+"/auth", msg)),
				problemIf(listed, invalid(base+"/auth", fmt.Sprintf("%s is also listed at %s, which would give the app the value; a connection's keys stay with Whisk, so remove it there", n, where))),
			)
		})...),
	)
}

func checkFlags(m Manifest) Problems {
	return slices.Concat(over.Map(slices.Sorted(maps.Keys(m.Flags)), func(name string) Problems {
		return flagProblems("/flags/"+name+"/remove_by", m.Flags[name])
	})...)
}

func flagProblems(path string, f Flag) Problems {
	switch {
	case f.RemoveBy == "":
		return nil
	case f.Kind != FlagRelease:
		return Problems{invalid(path, "only a release flag has a remove_by; a "+f.Kind+" flag stays, so remove remove_by")}
	}
	if _, err := time.Parse(time.DateOnly, f.RemoveBy); err != nil {
		return Problems{invalid(path, f.RemoveBy+" is not a day of the calendar; write it as YYYY-MM-DD")}
	}
	return nil
}

func lastNamed(hooks []Webhook, name string) int {
	for i, w := range slices.Backward(hooks) {
		if w.Name == name {
			return i
		}
	}
	return -1
}

func checkInbox(m Manifest) Problems {
	if m.Inbox == nil {
		return nil
	}
	clash := lastNamed(m.Webhooks, InboxSource)
	return slices.Concat(
		problemIf(clash >= 0, invalid(fmt.Sprintf("/webhooks/%d/name", clash), "the webhook name inbox is the inbox's own while inbox: is declared; rename the source")),
		problemIf(m.Inbox.Handler == m.Queue.Endpoint, invalid("/inbox/handler", "the inbox handler cannot be the queue endpoint")),
	)
}

func checkCallers(m Manifest) Problems {
	if accepted, _ := m.AcceptsCallers(); contains(accepted, m.Name) {
		return Problems{invalid(fmt.Sprintf("/accepted_callers/%d", index(accepted, m.Name)), m.Name+" is this app; an app always accepts its own calls, so remove it")}
	}
	return nil
}

func checkRedirects(found []redirects.Problem) Problems {
	return slices.Concat(over.Map(found, func(p redirects.Problem) Problems {
		return Problems{invalid(fmt.Sprintf("/redirects/%d/%s", p.Index, p.Field), p.Message)}
	})...)
}
