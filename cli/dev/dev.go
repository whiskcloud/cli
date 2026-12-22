package dev

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/manifest"
)

const Dir = ".whisk/dev"

type Options struct {
	AppDir   string
	Manifest manifest.Manifest
	Port     int
	Identity struct {
		As, Name, Audience string
		Groups, Roles      []string
	}
	Flags []string
	Env   []string
	Log   io.Writer
}

type Stack struct {
	Plan  Plan
	Ports Ports
	File  string
}

const (
	dockerQuick = time.Minute
	composeUp   = 30 * time.Minute
	composeDown = 5 * time.Minute
)

func when(cond bool, s string) string {
	if cond {
		return s
	}
	return ""
}

func allTaken(wanted int) bool { return wanted <= 0 }

func noneRunning(listing []byte) bool { return len(bytes.TrimSpace(listing)) == 0 }

func expired(now, deadline time.Time) bool { return !now.Before(deadline) }

func unreadable(err error) bool { return err != nil && !errors.Is(err, os.ErrNotExist) }

func secretsTemplate(names []string) string {
	blanks := lo.Map(names, func(n string, _ int) string { return n + "=\n" })
	return "# Values for the names under secrets: in whisk.yaml, one NAME=value per line.\n# This file is git-ignored; whisk dev reads it on start.\n" + strings.Join(blanks, "")
}

func reusable(src string, m manifest.Manifest, internal int, hostNet bool) (Ports, bool) {
	ports, ok := portsFromCompose(src)
	if !ok || BuildPlan(m, ports, internal, hostNet).Compose != src {
		return Ports{}, false
	}
	return ports, true
}

func usedPorts(m manifest.Manifest, p Ports) Ports {
	return Ports{Postgres: p.Postgres, PgBouncer: p.PgBouncer, Inngest: p.Inngest,
		Valkey: lo.Ternary(m.KV, p.Valkey, 0), Storage: lo.Ternary(m.Storage, p.Storage, 0), Console: lo.Ternary(m.Storage, p.Console, 0)}
}

type mapping struct {
	inside string
	host   int
}

func databasePorts(mappings []mapping) (int, int) {
	hosts := lo.FilterMap(mappings, func(m mapping, _ int) (int, bool) { return m.host, m.inside == "5432" })
	first := slices.IndexFunc(hosts, func(h int) bool { return h != 0 })
	if first < 0 {
		return 0, 0
	}
	last, _ := lo.Last(hosts[first+1:])
	return hosts[first], last
}

func inngestPort(src string, mapped int) int {
	if mapped != 0 || !strings.Contains(src, "network_mode: host") {
		return mapped
	}
	m := reInngestHost.FindStringSubmatch(src)
	if m == nil {
		return mapped
	}
	port, _ := strconv.Atoi(m[1])
	return port
}

var rePort = regexp.MustCompile(`127\.0\.0\.1:(\d+):(\d+)`)
var reInngestHost = regexp.MustCompile(`"--port", "(\d+)"`)

func portsFromCompose(src string) (Ports, bool) {
	mappings := lo.Map(rePort.FindAllStringSubmatch(src, -1), func(m []string, _ int) mapping {
		host, _ := strconv.Atoi(m[1])
		return mapping{inside: m[2], host: host}
	})
	published := lo.SliceToMap(mappings, func(m mapping) (string, int) { return m.inside, m.host })
	postgres, bouncer := databasePorts(mappings)
	p := Ports{Postgres: postgres, PgBouncer: bouncer, Inngest: inngestPort(src, published["8288"]),
		Valkey: published["6379"], Storage: published["9000"], Console: published["9001"]}
	return p, p.Postgres != 0 && p.PgBouncer != 0 && p.Inngest != 0
}

func downArgs(file, name string, wipe bool) []string {
	volumes := lo.Ternary(wipe, []string{"--volumes"}, nil)
	return slices.Concat([]string{"compose", "-f", file, "-p", "whisk-" + name, "down", "--remove-orphans"}, volumes)
}

func DownPlan(m manifest.Manifest) Plan {
	m.KV, m.Storage = true, true
	return BuildPlan(m, Ports{Postgres: 1, PgBouncer: 2, Inngest: 3, Valkey: 4, Storage: 5, Console: 6}, 7, false)
}

func (s Stack) Status() map[string]any {
	set := lo.SliceToMap(s.Plan.ExtraEnv, func(kv string) (string, any) {
		k, v, _ := strings.Cut(kv, "=")
		return strings.ToLower(k), v
	})
	return lo.Assign(map[string]any{
		"project":      s.Plan.Project,
		"database_url": s.Plan.DatabaseURL,
		"postgres_url": s.Plan.DirectURL,
		"inngest_url":  s.Plan.InngestURL,
		"compose_file": s.File,
	}, set)
}

func JSON(v any) string {
	out, _ := json.MarshalIndent(v, "", "  ")
	return string(out)
}
