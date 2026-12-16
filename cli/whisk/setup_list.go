package whisk

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"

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
	left = []setupItem{}
	for _, it := range list.Items {
		if it.Label != "" && (it.Done == nil || !*it.Done) {
			left = append(left, it)
		}
	}
	slices.SortStableFunc(left, func(a, b setupItem) int {
		switch {
		case a.Required == b.Required:
			return 0
		case a.Required:
			return -1
		}
		return 1
	})
	return *list.Ready, left, true
}

func setupLines(path string, ready bool, left []setupItem) []string {
	if len(left) == 0 {
		return nil
	}
	head := "Setup: the app needs these from the business before it works for its customers."
	if ready {
		head = "Setup: recommended, for the business to finish."
	}
	out := []string{head}
	for _, it := range left {
		mark := "recommended"
		switch {
		case it.Required:
			mark = "required"
		case it.Done == nil:
			mark = "check"
		}
		out = append(out, fmt.Sprintf("  [%s] %s: %s", mark, it.Label, it.Fix))
		for _, step := range it.Steps {
			out = append(out, "      - "+step)
		}
	}
	return append(out, "Walk the person through each, required ones first; whisk call GET "+path+" shows the list again.")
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
