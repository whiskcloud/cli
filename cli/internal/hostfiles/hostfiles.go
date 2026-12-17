package hostfiles

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"github.com/whisk-run/contract/manifest"
	cnames "github.com/whisk-run/contract/names"
	"gopkg.in/yaml.v3"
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

func Read(files []string, read func(string) []byte) Found {
	set := map[string]bool{}
	for _, f := range files {
		set[f] = true
	}
	f := Found{Env: map[string]string{}}
	for _, src := range []struct {
		name  string
		parse func([]byte) (Found, error)
	}{
		{"Procfile", parseProcfile},
		{"app.json", parseAppJSON},
		{"render.yaml", parseRender},
		{"railway.json", parseRailwayJSON},
		{"railway.toml", parseRailwayTOML},
		{"fly.toml", parseFly},
	} {
		if !set[src.name] {
			continue
		}
		got, err := src.parse(read(src.name))
		f.Files = append(f.Files, src.name)
		if err != nil {
			f.Notes = append(f.Notes, fmt.Sprintf("%s could not be read (%v); carry what it sets across by hand.", src.name, err))
			continue
		}
		f = merge(f, got)
	}
	return finish(f, deps(set, read))
}

func merge(a, b Found) Found {
	first := func(x, y string) string {
		if x != "" {
			return x
		}
		return y
	}
	a.Web = first(a.Web, b.Web)
	a.Migrate = first(a.Migrate, b.Migrate)
	a.Health = first(a.Health, b.Health)
	a.Dockerfile = first(a.Dockerfile, b.Dockerfile)
	a.Database = a.Database || b.Database
	a.KV = a.KV || b.KV
	for _, w := range b.Workers {
		if !hasWorker(a.Workers, w) {
			a.Workers = append(a.Workers, w)
		}
	}
	a.Secrets = append(a.Secrets, b.Secrets...)
	for k, v := range b.Env {
		if _, ok := a.Env[k]; !ok {
			a.Env[k] = v
		}
	}
	a.Crons = append(a.Crons, b.Crons...)
	a.Notes = append(a.Notes, b.Notes...)
	return a
}

func hasWorker(ws []Worker, w Worker) bool {
	for _, x := range ws {
		if x.Name == w.Name || x.Command == w.Command {
			return true
		}
	}
	return false
}

func finish(f Found, d string) Found {
	seen := map[string]bool{}
	var ws []Worker
	for _, w := range f.Workers {
		w.Name = workerName(w.Name, seen)
		w.Database = manifest.WorkerPooled
		switch queueKind(w.Command, d) {
		case "postgres":
			w.Database = manifest.WorkerDirect
		case "redis":
			f.KV = true
		}
		ws = append(ws, w)
	}
	if len(ws) > MaxWorkers {
		for _, w := range ws[MaxWorkers:] {
			f.Notes = append(f.Notes, fmt.Sprintf("Worker %s (`%s`) is past the %d an app may run; fold it into another worker or rewrite it as functions.", w.Name, w.Command, MaxWorkers))
		}
		ws = ws[:MaxWorkers]
	}
	f.Workers = ws
	for _, c := range f.Crons {
		f.Notes = append(f.Notes, fmt.Sprintf("%s runs `%s` on the schedule `%s`; make it a function with that cron, calling the same code.", c.From, c.Command, c.Schedule))
	}
	f.Secrets = names(f.Secrets, f.Env)
	for k, v := range f.Env {
		switch {
		case platformVars[k] || strings.HasPrefix(k, "WHISK_") || !reSecret.MatchString(k):
			delete(f.Env, k)
		case !fits(v, maxEnv):
			delete(f.Env, k)
			f.Notes = append(f.Notes, fmt.Sprintf("The setting %s is too long for env: or holds characters it cannot; set it by hand.", k))
		}
	}
	if !fits(f.Migrate, maxCommand) {
		f.Migrate = ""
		f.Notes = append(f.Notes, "The release command is too long for migrate: or holds characters it cannot; write migrate: by hand.")
	}
	var kept []Worker
	for _, w := range f.Workers {
		if fits(w.Command, maxCommand) {
			kept = append(kept, w)
		} else {
			f.Notes = append(f.Notes, fmt.Sprintf("Worker %s's command is too long or holds characters whisk.yaml cannot; write it by hand.", w.Name))
		}
	}
	f.Workers = kept
	if !fits(f.Dockerfile, maxPath) {
		f.Dockerfile = ""
	}
	if !strings.HasPrefix(f.Health, "/") || !fits(f.Health, maxPath) {
		f.Health = ""
	}
	if f.Web != "" {
		f.Notes = append(f.Notes, fmt.Sprintf("The web process started with `%s`; make that the image's start command (the Dockerfile's CMD, or the start script Railpack finds), listening on PORT.", f.Web))
	}
	return f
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

func workerName(raw string, seen map[string]bool) string {
	n := strings.Trim(reWorkerName.ReplaceAllString(strings.ToLower(raw), "-"), "-")
	if n == "" || n[0] < 'a' || n[0] > 'z' {
		n = "worker-" + n
		n = strings.TrimSuffix(n, "-")
	}
	if len(n) > 30 {
		n = strings.TrimRight(n[:30], "-")
	}
	base := n
	for i := 2; seen[n]; i++ {
		suffix := fmt.Sprintf("-%d", i)
		if len(base)+len(suffix) > 30 {
			base = strings.TrimRight(base[:30-len(suffix)], "-")
		}
		n = base + suffix
	}
	seen[n] = true
	return n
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
	f := Found{Env: map[string]string{}}
	for k, raw := range a.Env {
		var plain string
		if json.Unmarshal(raw, &plain) == nil {
			f.Env[k] = plain
			continue
		}
		var v struct {
			Value     *string `json:"value"`
			Generator string  `json:"generator"`
		}
		_ = json.Unmarshal(raw, &v)
		if v.Value != nil && v.Generator == "" {
			f.Env[k] = *v.Value
		} else {
			f.Secrets = append(f.Secrets, k)
		}
	}
	for _, raw := range a.Addons {
		var plan string
		if json.Unmarshal(raw, &plan) != nil {
			var o struct {
				Plan string `json:"plan"`
			}
			_ = json.Unmarshal(raw, &o)
			plan = o.Plan
		}
		switch {
		case strings.HasPrefix(plan, "heroku-postgresql"):
			f.Database = true
		case strings.HasPrefix(plan, "heroku-redis"), strings.HasPrefix(plan, "heroku-key-value"):
			f.KV = true
		case plan != "":
			f.Notes = append(f.Notes, fmt.Sprintf("app.json adds the add-on %s; find what Whisk has built in for it, or keep it as an outside service and add its key as a secret.", plan))
		}
	}
	return f, nil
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

func parseRender(src []byte) (Found, error) {
	var r struct {
		Services  []renderService  `yaml:"services"`
		Databases []map[string]any `yaml:"databases"`
	}
	if err := yaml.Unmarshal(src, &r); err != nil {
		return Found{}, err
	}
	f := Found{Env: map[string]string{}, Database: len(r.Databases) > 0}
	webs := 0
	for _, s := range r.Services {
		switch s.Type {
		case "web", "pserv":
			webs++
			if webs > 1 {
				f.Notes = append(f.Notes, fmt.Sprintf("render.yaml has another web service, %s; on Whisk it is an app of its own, with its own whisk.yaml.", s.Name))
				continue
			}
			f.Web, f.Migrate, f.Health, f.Dockerfile = s.StartCommand, s.PreDeployCommand, s.HealthCheckPath, s.DockerfilePath
			if s.Disk != nil {
				f.Notes = append(f.Notes, fmt.Sprintf("%s has a persistent disk; Whisk apps have none, so files it keeps there move to storage (storage: true).", s.Name))
			}
		case "worker", "background_worker":
			f.Workers = append(f.Workers, Worker{Name: s.Name, Command: s.StartCommand})
		case "cron":
			f.Crons = append(f.Crons, Cron{Name: s.Name, Schedule: s.Schedule, Command: s.StartCommand, From: "Render's cron job " + s.Name})
		case "redis", "keyvalue":
			f.KV = true
			continue
		}
		for _, v := range s.EnvVars {
			switch {
			case v.FromDatabase != nil:
				f.Database = true
			case v.FromService != nil:
				if v.FromService.Type == "redis" || v.FromService.Type == "keyvalue" {
					f.KV = true
				}
			case v.FromGroup != "":
				f.Notes = append(f.Notes, fmt.Sprintf("render.yaml reads settings from the environment group %s; list its secret names under secrets: and its plain values under env:.", v.FromGroup))
			case v.Value != nil:
				f.Env[v.Key] = *v.Value
			case v.Key != "":
				f.Secrets = append(f.Secrets, v.Key)
			}
		}
	}
	return f, nil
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

func parseRailwayTOML(src []byte) (Found, error) {
	var r railway
	if err := toml.Unmarshal(src, &r); err != nil {
		return Found{}, err
	}
	return fromRailway(r), nil
}

func fromRailway(r railway) Found {
	f := Found{Env: map[string]string{}, Dockerfile: r.Build.DockerfilePath, Health: r.Deploy.HealthcheckPath}
	switch c := r.Deploy.PreDeployCommand.(type) {
	case string:
		f.Migrate = c
	case []any:
		var parts []string
		for _, p := range c {
			if s, ok := p.(string); ok && s != "" {
				parts = append(parts, s)
			}
		}
		f.Migrate = strings.Join(parts, " && ")
	}
	if r.Deploy.CronSchedule != "" {
		f.Crons = append(f.Crons, Cron{Schedule: r.Deploy.CronSchedule, Command: r.Deploy.StartCommand, From: "Railway's cron service"})
	} else {
		f.Web = r.Deploy.StartCommand
	}
	return f
}

func parseFly(src []byte) (Found, error) {
	var c struct {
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
	if err := toml.Unmarshal(src, &c); err != nil {
		return Found{}, err
	}
	f := Found{Env: map[string]string{}, Dockerfile: c.Build.Dockerfile, Migrate: c.Deploy.ReleaseCommand}
	for k, v := range c.Env {
		f.Env[k] = fmt.Sprint(v)
	}
	web := map[string]bool{"app": true}
	if c.HTTPService != nil {
		if len(c.HTTPService.Processes) > 0 {
			web = map[string]bool{}
			for _, p := range c.HTTPService.Processes {
				web[p] = true
			}
		}
		for _, ch := range c.HTTPService.Checks {
			if ch.Path != "" && f.Health == "" {
				f.Health = ch.Path
			}
		}
	}
	for _, name := range sortedKeys(c.Checks) {
		if ch := c.Checks[name]; ch.Type == "http" && ch.Path != "" && f.Health == "" {
			f.Health = ch.Path
		}
	}
	for _, name := range sortedKeys(c.Processes) {
		if web[name] {
			if f.Web == "" {
				f.Web = c.Processes[name]
			}
			continue
		}
		f.Workers = append(f.Workers, Worker{Name: name, Command: c.Processes[name]})
	}
	if c.Mounts != nil {
		f.Notes = append(f.Notes, "fly.toml mounts a volume; Whisk apps have no disk, so files kept there move to storage (storage: true).")
	}
	return f, nil
}

func sortedKeys[V any](m map[string]V) []string {
	return append([]string{}, slices.Sorted(maps.Keys(m))...)
}
