package webpush

import (
	"cmp"
	"encoding/json"
	"maps"
	"strings"

	"github.com/whisk-run/contract/signinlook"
)

const InstallPath = "/.whisk/manifest.webmanifest"

type Install struct {
	Name       string `json:"name"`
	Colour     string `json:"colour,omitempty"`
	Background string `json:"background,omitempty"`
	Icon       string `json:"icon,omitempty"`
	IconType   string `json:"icon_type,omitempty"`
}

func Manifest(in Install) []byte {
	name := cmp.Or(strings.TrimSpace(in.Name), "App")
	b, _ := json.Marshal(maps.Collect(func(yield func(string, any) bool) {
		_ = yield("name", name) && yield("short_name", shortName(name)) &&
			yield("start_url", "/") && yield("scope", "/") && yield("display", "standalone") &&
			yield("theme_color", colourOr(in.Colour, signinlook.DefaultColour)) &&
			yield("background_color", colourOr(in.Background, signinlook.DefaultBackground)) &&
			in.Icon != "" && yield("icons", []map[string]string{{"src": in.Icon, "sizes": "any", "type": in.IconType, "purpose": "any"}})
	}))
	return b
}

func shortName(name string) string {
	r := []rune(name)
	if len(r) <= 12 {
		return name
	}
	return strings.TrimSpace(string(r[:12]))
}

func colourOr(v, or string) string {
	c, ok := signinlook.Parse(v)
	if !ok {
		return or
	}
	return c.Hex()
}
