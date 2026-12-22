package manifest

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/connect"
	"github.com/whisk-run/contract/over"
)

func mapped(obj map[string]any, value func(string, any) any) map[string]any {
	return over.Table(slices.Sorted(maps.Keys(obj)), func(k string) (string, any) { return k, value(k, obj[k]) })
}

func withFlagKinds(in map[string]Flag) map[string]Flag {
	return over.Table(slices.Sorted(maps.Keys(in)), func(name string) (string, Flag) {
		return name, Flag{Kind: cmp.Or(in[name].Kind, FlagRelease), RemoveBy: in[name].RemoveBy}
	})
}

func withFlagDays(obj map[string]any) map[string]any {
	flags, _ := obj["flags"].(map[string]any)
	if len(flags) == 0 {
		return obj
	}
	fixed := mapped(flags, func(_ string, f any) any { return withFlagDay(f) })
	return mapped(obj, func(k string, v any) any {
		if k == "flags" {
			return fixed
		}
		return v
	})
}

func withFlagDay(f any) any {
	fm, ok := f.(map[string]any)
	if !ok {
		return f
	}
	return mapped(fm, func(k string, v any) any {
		if t, ok := v.(time.Time); ok && k == "remove_by" {
			return t.UTC().Format(time.DateOnly)
		}
		return v
	})
}

func withRawDefaults(obj map[string]any) map[string]any {
	fns, _ := obj["functions"].([]any)
	if len(fns) == 0 {
		return obj
	}
	filled := over.Map(fns, withRetries)
	return mapped(obj, func(k string, v any) any {
		if k == "functions" {
			return filled
		}
		return v
	})
}

func withRetries(f any) any {
	fm, _ := f.(map[string]any)
	_, set := fm["retries"]
	keys := slices.Concat(slices.Sorted(maps.Keys(fm)), map[bool][]string{false: {"retries"}}[set])
	return over.Table(keys, func(k string) (string, any) {
		if v, ok := fm[k]; ok {
			return k, v
		}
		return k, 3
	})
}

var ignoredKeys = []string{"promoted"}

func withoutIgnored(obj map[string]any) map[string]any {
	names := over.Keep(slices.Sorted(maps.Keys(obj)), func(k string) bool { return !slices.Contains(ignoredKeys, k) })
	return over.Table(names, func(k string) (string, any) { return k, obj[k] })
}

func withDefaults(m Manifest) Manifest {
	return Manifest{
		Whisk:            m.Whisk,
		Name:             m.Name,
		Title:            strings.TrimSpace(m.Title),
		Description:      strings.TrimSpace(m.Description),
		Category:         strings.TrimSpace(m.Category),
		Routes:           defaultRoutes(m.Routes),
		Health:           Health{Path: cmp.Or(m.Health.Path, "/health"), Timeout: cmp.Or(m.Health.Timeout, 90)},
		Admin:            m.Admin,
		MCP:              m.MCP,
		Native:           m.Native,
		Database:         cmp.Or(m.Database, "app"),
		Migrate:          m.Migrate,
		DatabaseRole:     cmp.Or(m.DatabaseRole, DatabaseRoleOwner),
		Build:            Build{Dockerfile: m.Build.Dockerfile, Secrets: orEmpty(m.Build.Secrets)},
		Secrets:          orEmpty(m.Secrets),
		Env:              orNoEntries(m.Env),
		Queue:            Queue{Endpoint: cmp.Or(m.Queue.Endpoint, "/.whisk/inngest")},
		Functions:        orEmpty(m.Functions),
		Webhooks:         over.Map(m.Webhooks, defaultWebhook),
		Inbox:            defaultInbox(m.Inbox),
		Static:           orEmpty(m.Static),
		Redirects:        orEmpty(m.Redirects),
		RedirectsFile:    m.RedirectsFile,
		Storage:          m.Storage,
		KV:               m.KV,
		KVEvict:          m.KVEvict,
		Email:            m.Email,
		AlwaysOn:         m.AlwaysOn,
		Extensions:       orEmpty(slices.Clone(m.Extensions)),
		B2B:              m.B2B,
		Commerce:         m.Commerce,
		Content:          m.Content,
		Suite:            m.Suite,
		Workers:          over.Map(m.Workers, defaultWorker),
		Calls:            orEmpty(m.Calls),
		AcceptedCallers:  defaultCallers(m.AcceptedCallers),
		Connections:      defaultConnections(m.Connections),
		ProposeConns:     m.ProposeConns,
		ProposeSecrets:   m.ProposeSecrets,
		Flags:            withFlagKinds(m.Flags),
		CustomerIdentity: cmp.Or(m.CustomerIdentity, CustomerIdentityNone),
		SignIn:           defaultSignIn(m.SignIn),
		Network:          m.Network,
		Previews:         Previews{Database: cmp.Or(m.Previews.Database, "empty"), TTLDays: cmp.Or(m.Previews.TTLDays, 3)},
		Egress:           cmp.Or(m.Egress, EgressOpen),
		Managed:          m.Managed,
		Analytics:        m.Analytics,
	}
}

func defaultRoutes(r Routes) Routes {
	return Routes{
		Public:       orEmpty(r.Public),
		Apps:         orEmpty(r.Apps),
		Challenge:    orEmpty(r.Challenge),
		CSRFOff:      orEmpty(r.CSRFOff),
		Headers:      orNoEntries(r.Headers),
		DeviceHeader: r.DeviceHeader,
	}
}

func defaultWorker(w Worker) Worker {
	return Worker{Name: w.Name, Command: w.Command, Database: cmp.Or(w.Database, WorkerPooled)}
}

func defaultWebhook(w Webhook) Webhook {
	return Webhook{Name: w.Name, Preset: w.Preset, Secret: w.Secret, Handler: w.Handler, IPAllowlist: orEmpty(w.IPAllowlist), HMAC: w.HMAC, Handshake: w.Handshake}
}

func defaultInbox(in *Inbox) *Inbox {
	if in == nil {
		return nil
	}
	return &Inbox{Handler: in.Handler, AllowFrom: orEmpty(in.AllowFrom)}
}

func defaultCallers(callers *[]string) *[]string {
	if callers == nil {
		return nil
	}
	list := orEmpty(*callers)
	return &list
}

func defaultConnections(conns map[string]connect.Connection) map[string]connect.Connection {
	return over.Table(slices.Sorted(maps.Keys(conns)), func(name string) (string, connect.Connection) {
		return name, conns[name].WithDefaults()
	})
}

func defaultSignIn(s *SignIn) *SignIn {
	if s == nil {
		return nil
	}
	return &SignIn{
		Logo:       s.Logo,
		Colour:     s.Colour,
		Background: s.Background,
		Text:       s.Text,
		Font:       cmp.Or(s.Font, FontWhisk),
		Corners:    cmp.Or(s.Corners, CornersRounded),
		LogoSHA256: s.LogoSHA256,
		LogoType:   s.LogoType,
	}
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func orNoEntries[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}
