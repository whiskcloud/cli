//purity:shell

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

func diagDomains(w http.ResponseWriter, req *http.Request) {
	var in domainAsk
	dec := json.NewDecoder(req.Body)
	if err := dec.Decode(&in); err != nil {
		writeJSON(w, 400, map[string]string{"error": "a JSON body with an op is required"})
		return
	}
	app := nonEmpty(in.App)
	if app != nil {
		writeJSON(w, 200, foreignDomains(req.Context(), *app))
		return
	}
	if no := domainOpRefusal(in.Op); no != nil {
		refuse(w, no)
		return
	}
	out, err := runDomainOp(req.Context(), in)
	answerDomains(w, out, err)
}

func runDomainOp(ctx context.Context, in domainAsk) (map[string]any, error) {
	switch in.Op {
	case "add":
		d, err := domains.Add(ctx, in.Hostname)
		return map[string]any{"status": 201, "domain": d}, err
	case "verify":
		d, err := domains.Verify(ctx, in.ID)
		return map[string]any{"status": 200, "domain": d}, err
	case "remove":
		return map[string]any{"status": 204}, domains.Remove(ctx, in.ID)
	default:
		items, err := domains.List(ctx)
		return map[string]any{"status": 200, "items": items}, err
	}
}

func answerDomains(w http.ResponseWriter, out map[string]any, err error) {
	status, body := domainsAnswer(out, err)
	writeJSON(w, status, body)
}

func foreignDomains(ctx context.Context, app string) map[string]any {
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(bounded, http.MethodGet, siblingAppURL(platformURL(), app)+"/domains", nil)
	if err != nil {
		return unanswered(err)
	}
	req.Header.Set("Authorization", "Bearer "+env("WHISK_SERVICE_TOKEN", ""))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return unanswered(err)
	}
	defer resp.Body.Close()
	var body struct {
		Error PlatformError `json:"error"`
	}
	dec := json.NewDecoder(resp.Body)
	_ = dec.Decode(&body)
	return map[string]any{"status": resp.StatusCode, "error": body.Error}
}
