package whisk

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/manifest"
)

type setupItem struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Required bool     `json:"required"`
	Done     *bool    `json:"done"`
	Fix      string   `json:"fix,omitempty"`
	Steps    []string `json:"steps,omitempty"`
}

func setupLeft(body []byte) (ready bool, left []setupItem, ok bool) {
	var list struct {
		Ready *bool       `json:"ready"`
		Items []setupItem `json:"items"`
	}
	if json.Unmarshal(body, &list) != nil || list.Ready == nil {
		return false, nil, false
	}
	open := lo.Filter(list.Items, func(it setupItem, _ int) bool { return it.Label != "" && (it.Done == nil || !*it.Done) })
	required := func(it setupItem, _ int) bool { return it.Required }
	return *list.Ready, lo.Flatten([][]setupItem{lo.Filter(open, required), lo.Reject(open, required)}), true
}

func setupLines(path string, ready bool, left []setupItem) []string {
	if len(left) == 0 {
		return nil
	}
	head := lo.Ternary(ready, "Setup: recommended, for the business to finish.", "Setup: the app needs these from the business before it works for its customers.")
	items := lo.FlatMap(left, func(it setupItem, _ int) []string {
		return slices.Concat([]string{fmt.Sprintf("  [%s] %s: %s", setupMark(it), it.Label, it.Fix)},
			lo.Map(it.Steps, func(step string, _ int) string { return "      - " + step }))
	})
	return slices.Concat([]string{head}, items, []string{"Walk the person through each, required ones first; whisk call GET " + path + " shows the list again."})
}

func setupMark(it setupItem) string {
	switch {
	case it.Required:
		return "required"
	case it.Done == nil:
		return "check"
	}
	return "recommended"
}

func setupPathOf(m manifest.Manifest, loadErr error, appURL string) string {
	if loadErr != nil || m.Admin == nil || appURL == "" {
		return ""
	}
	return m.Admin.Setup
}

func setupAnswerUsable(a callAnswer, err error) bool {
	return err == nil && a.Status == http.StatusOK && !a.Truncated
}

func setupAnswered(path string, a callAnswer, err error) (map[string]any, []string) {
	if !setupAnswerUsable(a, err) {
		return nil, nil
	}
	return setupView(path, a.Body)
}

func setupView(path string, body []byte) (map[string]any, []string) {
	ready, left, ok := setupLeft(body)
	if !ok {
		return nil, nil
	}
	return map[string]any{"path": path, "ready": ready, "left": left}, setupLines(path, ready, left)
}

func printSetup(w io.Writer, lines []string) {
	for _, l := range lines {
		fmt.Fprintln(w, l)
	}
}
