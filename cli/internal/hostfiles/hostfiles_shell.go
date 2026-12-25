//purity:shell

package hostfiles

import (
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

func parseRailwayTOML(src []byte) (Found, error) {
	var r railway
	if err := toml.Unmarshal(src, &r); err != nil {
		return Found{}, err
	}
	return fromRailway(r), nil
}
