//purity:shell

package hostfiles

import (
	"encoding/json"
	"fmt"

	"github.com/pelletier/go-toml/v2"
	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

func Read(files []string, read func(string) []byte) Found {
	set := over.Set(files)
	present := lo.Filter([]hostSource{
		{"Procfile", parseProcfile},
		{"app.json", parseAppJSON},
		{"render.yaml", parseRender},
		{"railway.json", parseRailwayJSON},
		{"railway.toml", parseRailwayTOML},
		{"fly.toml", parseFly},
	}, func(s hostSource, _ int) bool { return set[s.name] })
	found := over.Fold(present, Found{Env: map[string]string{}}, func(f Found, s hostSource) Found {
		got, err := s.parse(read(s.name))
		return taken(f, s.name, got, err)
	})
	return finish(found, deps(set, read))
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

func parseRender(src []byte) (Found, error) {
	var r renderFile
	if err := yaml.Unmarshal(src, &r); err != nil {
		return Found{}, err
	}
	return renderFound(r), nil
}

func parseFly(src []byte) (Found, error) {
	var c flyConfig
	if err := toml.Unmarshal(src, &c); err != nil {
		return Found{}, err
	}
	return fromFly(c), nil
}
