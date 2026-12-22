package connect

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/whisk-run/contract/names"
	"github.com/whisk-run/contract/over"
)

var (
	settingRef   = regexp.MustCompile(`\{setting\.(` + names.SecretPattern + `)\}`)
	SettingValue = regexp.MustCompile(`^[A-Za-z0-9._~@:/-]{1,253}$`)
)

const SettingPlaceholder = "setting"

func Settings(c Connection) []string {
	raw, _ := json.Marshal(c)
	names := over.Map(settingRef.FindAllStringSubmatch(string(raw), -1), func(m []string) string { return m[1] })
	return slices.Sorted(slices.Values(over.Unique(names)))
}

func FillSettings(c Connection, values map[string]string) (Connection, error) {
	for _, name := range Settings(c) {
		v, ok := values[name]
		if !ok || v == "" {
			return c, fmt.Errorf("%s is not set, and the connection needs it", name)
		}
		if !SettingValue.MatchString(v) {
			return c, fmt.Errorf("%s may hold only letters, digits and . _ ~ @ : / -, up to 253", name)
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	filled := settingRef.ReplaceAllStringFunc(string(raw), func(m string) string {
		return values[settingRef.FindStringSubmatch(m)[1]]
	})
	var out Connection
	if err := json.Unmarshal([]byte(filled), &out); err != nil {
		return c, err
	}
	return out, nil
}
