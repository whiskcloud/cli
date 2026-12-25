package hostfiles

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/over"

	"github.com/whisk-run/contract/manifest"
	cnames "github.com/whisk-run/contract/names"
)

const MaxWorkers = manifest.MaxWorkers

type Worker struct {
	Name     string
	Command  string
	Database string
}

type Cron struct {
	Name     string
	Schedule string
	Command  string
	From     string
}

type Found struct {
	Files      []string
	Web        string
	Migrate    string
	Workers    []Worker
	Health     string
	Dockerfile string
	Secrets    []string
	Env        map[string]string
	Database   bool
	KV         bool
	Crons      []Cron
	Notes      []string
}

func (f Found) Empty() bool { return len(f.Files) == 0 }

var (
	reSecret     = cnames.SecretName
	reWorkerName = regexp.MustCompile(`[^a-z0-9]+`)
	platformVars = map[string]bool{"PORT": true, "DATABASE_URL": true, "REDIS_URL": true, "REDIS_TLS_URL": true, "HOST": true}
)

type hostSource struct {
	name  string
	parse func([]byte) (Found, error)
}

func taken(f Found, name string, got Found, err error) Found {
	if err != nil {
		return merge(f, Found{Files: []string{name}, Notes: []string{fmt.Sprintf("%s could not be read (%v); carry what it sets across by hand.", name, err)}})
	}
	return merge(merge(f, Found{Files: []string{name}}), got)
}

func merge(a, b Found) Found {
	return Found{
		Files:      slices.Concat(a.Files, b.Files),
		Web:        cmp.Or(a.Web, b.Web),
		Migrate:    cmp.Or(a.Migrate, b.Migrate),
		Workers:    over.Fold(b.Workers, a.Workers, withWorker),
		Health:     cmp.Or(a.Health, b.Health),
		Dockerfile: cmp.Or(a.Dockerfile, b.Dockerfile),
		Secrets:    slices.Concat(a.Secrets, b.Secrets),
		Env:        lo.Assign(b.Env, a.Env),
		Database:   a.Database || b.Database,
		KV:         a.KV || b.KV,
		Crons:      slices.Concat(a.Crons, b.Crons),
		Notes:      slices.Concat(a.Notes, b.Notes),
	}
}

func withWorker(ws []Worker, w Worker) []Worker {
	if hasWorker(ws, w) {
		return ws
	}
	return slices.Concat(ws, []Worker{w})
}

func hasWorker(ws []Worker, w Worker) bool {
	return slices.ContainsFunc(ws, func(x Worker) bool { return x.Name == w.Name || x.Command == w.Command })
}

func named(ws []Worker) []Worker {
	return over.Fold(ws, []Worker(nil), func(done []Worker, w Worker) []Worker {
		used := lo.Map(done, func(x Worker, _ int) string { return x.Name })
		return slices.Concat(done, []Worker{{Name: workerName(w.Name, used), Command: w.Command, Database: w.Database}})
	})
}

func pooledOrDirect(w Worker, deps string) Worker {
	return Worker{Name: w.Name, Command: w.Command,
		Database: lo.Ternary(queueKind(w.Command, deps) == "postgres", manifest.WorkerDirect, manifest.WorkerPooled)}
}

func finish(f Found, d string) Found {
	all := lo.Map(named(f.Workers), func(w Worker, _ int) Worker { return pooledOrDirect(w, d) })
	ws := all[:min(len(all), MaxWorkers)]
	past := lo.Map(all[len(ws):], func(w Worker, _ int) string {
		return fmt.Sprintf("Worker %s (`%s`) is past the %d an app may run; fold it into another worker or rewrite it as functions.", w.Name, w.Command, MaxWorkers)
	})
	crons := lo.Map(f.Crons, func(c Cron, _ int) string {
		return fmt.Sprintf("%s runs `%s` on the schedule `%s`; make it a function with that cron, calling the same code.", c.From, c.Command, c.Schedule)
	})
	carried := lo.Filter(sortedKeys(f.Env), func(k string, _ int) bool {
		return !platformVars[k] && !strings.HasPrefix(k, "WHISK_") && reSecret.MatchString(k)
	})
	settings, long := lo.FilterReject(carried, func(k string, _ int) bool { return fits(f.Env[k], maxEnv) })
	unfitSettings := lo.Map(long, func(k string, _ int) string {
		return fmt.Sprintf("The setting %s is too long for env: or holds characters it cannot; set it by hand.", k)
	})
	migrates := fits(f.Migrate, maxCommand)
	kept, unfit := lo.FilterReject(ws, func(w Worker, _ int) bool { return fits(w.Command, maxCommand) })
	unfitWorkers := lo.Map(unfit, func(w Worker, _ int) string {
		return fmt.Sprintf("Worker %s's command is too long or holds characters whisk.yaml cannot; write it by hand.", w.Name)
	})
	return Found{
		Files:      f.Files,
		Web:        f.Web,
		Migrate:    lo.Ternary(migrates, f.Migrate, ""),
		Workers:    slices.Concat(kept),
		Health:     lo.Ternary(strings.HasPrefix(f.Health, "/") && fits(f.Health, maxPath), f.Health, ""),
		Dockerfile: lo.Ternary(fits(f.Dockerfile, maxPath), f.Dockerfile, ""),
		Secrets:    names(f.Secrets, f.Env),
		Env:        lo.SliceToMap(settings, func(k string) (string, string) { return k, f.Env[k] }),
		Database:   f.Database,
		KV:         f.KV || lo.ContainsBy(all, func(w Worker) bool { return queueKind(w.Command, d) == "redis" }),
		Crons:      f.Crons,
		Notes: slices.Concat(f.Notes, past, crons, unfitSettings,
			note(!migrates, "The release command is too long for migrate: or holds characters it cannot; write migrate: by hand."),
			unfitWorkers,
			note(f.Web != "", fmt.Sprintf("The web process started with `%s`; make that the image's start command (the Dockerfile's CMD, or the start script Railpack finds), listening on PORT.", f.Web))),
	}
}

func note(wanted bool, text string) []string {
	if !wanted {
		return nil
	}
	return []string{text}
}

type candidate struct {
	name, base string
	number     int
}

func workerStem(raw string) string {
	n := strings.Trim(reWorkerName.ReplaceAllString(strings.ToLower(raw), "-"), "-")
	if n == "" || n[0] < 'a' || n[0] > 'z' {
		return clipped(strings.TrimSuffix("worker-"+n, "-"))
	}
	return clipped(n)
}

func clipped(n string) string {
	if len(n) <= 30 {
		return n
	}
	return strings.TrimRight(n[:30], "-")
}

const (
	maxCommand = 500
	maxEnv     = 4096
	maxPath    = 200
)

func fits(v string, max int) bool {
	if len(v) > max || !utf8.ValidString(v) {
		return false
	}
	return strings.IndexFunc(v, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) < 0
}

func Clean(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) || r == 0xFFFE || r == 0xFFFF {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(text, "?"))
}

func workerName(raw string, used []string) string {
	stem := workerStem(raw)
	return over.While(candidate{name: stem, base: stem, number: 2},
		func(c candidate) bool { return slices.Contains(used, c.name) },
		numbered).name
}

func numbered(c candidate) candidate {
	suffix := fmt.Sprintf("-%d", c.number)
	base := roomFor(c.base, suffix)
	return candidate{name: base + suffix, base: base, number: c.number + 1}
}

func roomFor(base, suffix string) string {
	if len(base)+len(suffix) <= 30 {
		return base
	}
	return strings.TrimRight(base[:30-len(suffix)], "-")
}

func serviceAt(services []renderService, at int) renderService {
	if at < 0 {
		return renderService{}
	}
	return services[at]
}

func railwayCrons(r railway) []Cron {
	if r.Deploy.CronSchedule == "" {
		return nil
	}
	return []Cron{{Schedule: r.Deploy.CronSchedule, Command: r.Deploy.StartCommand, From: "Railway's cron service"}}
}

func queueKind(command, deps string) string {
	for _, text := range []string{command, deps} {
		t := strings.ToLower(text)
		switch {
		case rePostgresQueue.MatchString(t):
			return "postgres"
		case reRedisQueue.MatchString(t):
			return "redis"
		}
	}
	return ""
}

var (
	rePostgresQueue = word("graphile-worker", "graphile_worker", "pg-boss", "good_job", "goodjob", "oban", "procrastinate", "riverqueue", "que", "pgqueuer")
	reRedisQueue    = word("sidekiq", "celery", "resque", "bullmq", "bull", "rq", "dramatiq", "arq", "huey", "asynq", "machinery")
)

func word(names ...string) *regexp.Regexp {
	quoted := slices.Collect(func(yield func(string) bool) {
		for _, n := range names {
			if !yield(regexp.QuoteMeta(n)) {
				return
			}
		}
	})
	return regexp.MustCompile(`(^|[^a-z0-9_-])(` + strings.Join(quoted, "|") + `)($|[^a-z0-9_-])`)
}

func deps(set map[string]bool, read func(string) []byte) string {
	return strings.Join(slices.Collect(func(yield func(string) bool) {
		for _, name := range []string{"package.json", "requirements.txt", "pyproject.toml", "Gemfile", "Gemfile.lock", "mix.exs", "go.mod"} {
			if set[name] && !yield(string(read(name))+"\n") {
				return
			}
		}
	}), "")
}

func names(list []string, env map[string]string) []string {
	secret := slices.Sorted(func(yield func(string) bool) {
		for _, n := range list {
			if _, plain := env[n]; plain || platformVars[n] || strings.HasPrefix(n, "WHISK_") || !reSecret.MatchString(n) {
				continue
			}
			if !yield(n) {
				return
			}
		}
	})
	return slices.Collect(func(yield func(string) bool) {
		for i, n := range secret {
			if i > 0 && secret[i-1] == n {
				continue
			}
			if !yield(n) {
				return
			}
		}
	})
}

func parseProcfile(src []byte) (Found, error) {
	procs := slices.Collect(func(yield func(Worker) bool) {
		for _, raw := range strings.Split(string(src), "\n") {
			line := strings.TrimSpace(raw)
			name, cmd, ok := strings.Cut(line, ":")
			if ok && !strings.HasPrefix(line, "#") && !yield(Worker{Name: strings.TrimSpace(name), Command: strings.TrimSpace(cmd)}) {
				return
			}
		}
	})
	return Found{
		Env:     map[string]string{},
		Web:     lastCommand(procs, "web"),
		Migrate: lastCommand(procs, "release"),
		Workers: slices.Collect(func(yield func(Worker) bool) {
			for _, w := range procs {
				if w.Name != "web" && w.Name != "release" && !yield(w) {
					return
				}
			}
		}),
	}, nil
}

func lastCommand(procs []Worker, name string) string {
	named := slices.Collect(func(yield func(string) bool) {
		for _, w := range procs {
			if w.Name == name && !yield(w.Command) {
				return
			}
		}
	})
	if len(named) == 0 {
		return ""
	}
	return named[len(named)-1]
}

type appSetting struct {
	key, value string
	plain      bool
}

func appSettingOf(key string, raw json.RawMessage) appSetting {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return appSetting{key, plain, true}
	}
	var v struct {
		Value     *string `json:"value"`
		Generator string  `json:"generator"`
	}
	_ = json.Unmarshal(raw, &v)
	if v.Value != nil && v.Generator == "" {
		return appSetting{key, *v.Value, true}
	}
	return appSetting{key: key}
}

func addonPlan(raw json.RawMessage) string {
	var plan string
	if json.Unmarshal(raw, &plan) == nil {
		return plan
	}
	var o struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.Plan
}

func herokuDatabase(plan string) bool { return strings.HasPrefix(plan, "heroku-postgresql") }

func herokuKV(plan string) bool {
	return strings.HasPrefix(plan, "heroku-redis") || strings.HasPrefix(plan, "heroku-key-value")
}

func keyValueType(kind string) bool { return kind == "redis" || kind == "keyvalue" }

func webType(kind string) bool { return kind == "web" || kind == "pserv" }

type settingKind int

const (
	settingNone settingKind = iota
	settingDatabase
	settingService
	settingGroup
	settingValue
	settingSecret
)

func (v renderEnvVar) kind() settingKind {
	switch {
	case v.FromDatabase != nil:
		return settingDatabase
	case v.FromService != nil:
		return settingService
	case v.FromGroup != "":
		return settingGroup
	case v.Value != nil:
		return settingValue
	case v.Key != "":
		return settingSecret
	}
	return settingNone
}

func renderNotes(s renderService, main bool) []string {
	switch {
	case webType(s.Type) && !main:
		return []string{fmt.Sprintf("render.yaml has another web service, %s; on Whisk it is an app of its own, with its own whisk.yaml.", s.Name)}
	case keyValueType(s.Type):
		return nil
	}
	groups := lo.FilterMap(s.EnvVars, func(v renderEnvVar, _ int) (string, bool) {
		return fmt.Sprintf("render.yaml reads settings from the environment group %s; list its secret names under secrets: and its plain values under env:.", v.FromGroup),
			v.kind() == settingGroup
	})
	disk := note(webType(s.Type) && s.Disk != nil, fmt.Sprintf("%s has a persistent disk; Whisk apps have none, so files it keeps there move to storage (storage: true).", s.Name))
	return slices.Concat(disk, groups)
}

type renderEnvVar struct {
	Key           string  `yaml:"key"`
	Value         *string `yaml:"value"`
	Sync          *bool   `yaml:"sync"`
	GenerateValue any     `yaml:"generateValue"`
	FromDatabase  any     `yaml:"fromDatabase"`
	FromService   *struct {
		Type string `yaml:"type"`
	} `yaml:"fromService"`
	FromGroup string `yaml:"fromGroup"`
}

type renderService struct {
	Type             string         `yaml:"type"`
	Name             string         `yaml:"name"`
	StartCommand     string         `yaml:"startCommand"`
	PreDeployCommand string         `yaml:"preDeployCommand"`
	HealthCheckPath  string         `yaml:"healthCheckPath"`
	DockerfilePath   string         `yaml:"dockerfilePath"`
	Schedule         string         `yaml:"schedule"`
	Disk             any            `yaml:"disk"`
	EnvVars          []renderEnvVar `yaml:"envVars"`
}

type renderFile struct {
	Services  []renderService  `yaml:"services"`
	Databases []map[string]any `yaml:"databases"`
}

func renderFound(r renderFile) Found {
	at := slices.IndexFunc(r.Services, func(s renderService) bool { return webType(s.Type) })
	web := serviceAt(r.Services, at)
	vars := lo.FlatMap(r.Services, func(s renderService, i int) []renderEnvVar {
		if keyValueType(s.Type) || webType(s.Type) && i != at {
			return nil
		}
		return s.EnvVars
	})
	ofKind := func(kind settingKind) []renderEnvVar {
		return lo.Filter(vars, func(v renderEnvVar, _ int) bool { return v.kind() == kind })
	}
	return Found{
		Web:        web.StartCommand,
		Migrate:    web.PreDeployCommand,
		Health:     web.HealthCheckPath,
		Dockerfile: web.DockerfilePath,
		Env:        lo.SliceToMap(ofKind(settingValue), func(v renderEnvVar) (string, string) { return v.Key, *v.Value }),
		Secrets:    lo.Map(ofKind(settingSecret), func(v renderEnvVar, _ int) string { return v.Key }),
		Database:   len(r.Databases) > 0 || len(ofKind(settingDatabase)) > 0,
		KV: lo.ContainsBy(r.Services, func(s renderService) bool { return keyValueType(s.Type) }) ||
			lo.ContainsBy(ofKind(settingService), func(v renderEnvVar) bool { return keyValueType(v.FromService.Type) }),
		Workers: lo.FilterMap(r.Services, func(s renderService, _ int) (Worker, bool) {
			return Worker{Name: s.Name, Command: s.StartCommand}, s.Type == "worker" || s.Type == "background_worker"
		}),
		Crons: lo.FilterMap(r.Services, func(s renderService, _ int) (Cron, bool) {
			return Cron{Name: s.Name, Schedule: s.Schedule, Command: s.StartCommand, From: "Render's cron job " + s.Name}, s.Type == "cron"
		}),
		Notes: lo.FlatMap(r.Services, func(s renderService, i int) []string { return renderNotes(s, i == at) }),
	}
}

func preDeploy(command any) string {
	switch c := command.(type) {
	case string:
		return c
	case []any:
		return strings.Join(lo.FilterMap(c, func(p any, _ int) (string, bool) {
			s, ok := p.(string)
			return s, ok && s != ""
		}), " && ")
	}
	return ""
}

type railway struct {
	Build struct {
		DockerfilePath string `json:"dockerfilePath" toml:"dockerfilePath"`
	} `json:"build" toml:"build"`
	Deploy struct {
		StartCommand     string `json:"startCommand" toml:"startCommand"`
		PreDeployCommand any    `json:"preDeployCommand" toml:"preDeployCommand"`
		HealthcheckPath  string `json:"healthcheckPath" toml:"healthcheckPath"`
		CronSchedule     string `json:"cronSchedule" toml:"cronSchedule"`
	} `json:"deploy" toml:"deploy"`
}

func parseRailwayJSON(src []byte) (Found, error) {
	var r railway
	if err := json.Unmarshal(src, &r); err != nil {
		return Found{}, err
	}
	return fromRailway(r), nil
}

func fromRailway(r railway) Found {
	return Found{Env: map[string]string{}, Dockerfile: r.Build.DockerfilePath, Health: r.Deploy.HealthcheckPath,
		Migrate: preDeploy(r.Deploy.PreDeployCommand), Web: lo.Ternary(r.Deploy.CronSchedule != "", "", r.Deploy.StartCommand), Crons: railwayCrons(r)}
}

type flyConfig struct {
	Build struct {
		Dockerfile string `toml:"dockerfile"`
	} `toml:"build"`
	Deploy struct {
		ReleaseCommand string `toml:"release_command"`
	} `toml:"deploy"`
	Env         map[string]any    `toml:"env"`
	Processes   map[string]string `toml:"processes"`
	Mounts      any               `toml:"mounts"`
	HTTPService *struct {
		Processes []string `toml:"processes"`
		Checks    []struct {
			Path string `toml:"path"`
		} `toml:"checks"`
	} `toml:"http_service"`
	Checks map[string]struct {
		Type string `toml:"type"`
		Path string `toml:"path"`
	} `toml:"checks"`
}

func flyWeb(c flyConfig) []string {
	if c.HTTPService == nil || len(c.HTTPService.Processes) == 0 {
		return []string{"app"}
	}
	return c.HTTPService.Processes
}

func flyServiceChecks(c flyConfig) []string {
	if c.HTTPService == nil {
		return nil
	}
	return lo.Map(c.HTTPService.Checks, func(ch flyCheck, _ int) string { return ch.Path })
}

type flyCheck = struct {
	Path string `toml:"path"`
}

func flyHealth(c flyConfig) string {
	served := flyServiceChecks(c)
	checked := lo.Map(sortedKeys(c.Checks), func(name string, _ int) string {
		return lo.Ternary(c.Checks[name].Type == "http", c.Checks[name].Path, "")
	})
	return cmp.Or(slices.Concat(served, checked)...)
}

func fromFly(c flyConfig) Found {
	web := flyWeb(c)
	served, workers := lo.FilterReject(sortedKeys(c.Processes), func(name string, _ int) bool { return slices.Contains(web, name) })
	return Found{
		Env:        lo.SliceToMap(sortedKeys(c.Env), func(k string) (string, string) { return k, fmt.Sprint(c.Env[k]) }),
		Dockerfile: c.Build.Dockerfile,
		Migrate:    c.Deploy.ReleaseCommand,
		Health:     flyHealth(c),
		Web:        cmp.Or(lo.Map(served, func(name string, _ int) string { return c.Processes[name] })...),
		Workers:    lo.Map(workers, func(name string, _ int) Worker { return Worker{Name: name, Command: c.Processes[name]} }),
		Notes:      note(c.Mounts != nil, "fly.toml mounts a volume; Whisk apps have no disk, so files kept there move to storage (storage: true)."),
	}
}

func sortedKeys[V any](m map[string]V) []string {
	return append([]string{}, slices.Sorted(maps.Keys(m))...)
}

func parseAppJSON(src []byte) (Found, error) {
	var a struct {
		Env     map[string]json.RawMessage `json:"env"`
		Addons  []json.RawMessage          `json:"addons"`
		Scripts struct {
			Postdeploy string `json:"postdeploy"`
		} `json:"scripts"`
	}
	if err := json.Unmarshal(src, &a); err != nil {
		return Found{}, err
	}
	settings := lo.Map(sortedKeys(a.Env), func(k string, _ int) appSetting { return appSettingOf(k, a.Env[k]) })
	plain, secret := lo.FilterReject(settings, func(s appSetting, _ int) bool { return s.plain })
	plans := lo.Map(a.Addons, func(raw json.RawMessage, _ int) string { return addonPlan(raw) })
	return Found{
		Env:      lo.SliceToMap(plain, func(s appSetting) (string, string) { return s.key, s.value }),
		Secrets:  lo.Map(secret, func(s appSetting, _ int) string { return s.key }),
		Database: lo.ContainsBy(plans, herokuDatabase),
		KV:       lo.ContainsBy(plans, herokuKV),
		Notes: lo.FilterMap(plans, func(plan string, _ int) (string, bool) {
			return fmt.Sprintf("app.json adds the add-on %s; find what Whisk has built in for it, or keep it as an outside service and add its key as a secret.", plan),
				plan != "" && !herokuDatabase(plan) && !herokuKV(plan)
		}),
	}, nil
}
