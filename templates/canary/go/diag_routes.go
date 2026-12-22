//purity:shell

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
)

func addDiagRoutes(r chi.Router, db *DB) {
	r.Get("/diag", func(w http.ResponseWriter, req *http.Request) { writeJSON(w, 200, diagReport()) })
	r.Get("/diag/rows", diagRows(db))
	r.Get("/diag/call", diagCall)
	r.Post("/diag/call", diagPost)
	r.Get("/diag/pg", diagPG)
	r.Post("/diag/pg/share", diagShare)
	r.Get("/diag/pg/read", diagRead)
	r.Post("/diag/pg/guard", diagGuard)
	r.Post("/diag/worker", diagWorkerNotify(db))
	r.Get("/diag/worker", diagWorkerSeen(db))
	r.Post("/diag/enqueue", diagEnqueue)
	r.Get("/diag/connect", diagConnect)
	r.Get("/diag/secret", diagSecret)
	r.Get("/diag/log-secret", diagLogSecret)
	r.Get("/diag/connection", diagConnection)
	r.Get("/diag/env", diagEnv)
	r.Get("/diag/marker", markerRoute)
	r.Post("/diag/domains", diagDomains)
	r.Get("/diag/kv", kvRoute)
	r.Get("/diag/sync", syncRoute)
	r.Get("/diag/store", storeRoute)
	r.Get("/diag/boom", func(w http.ResponseWriter, req *http.Request) { panic("deliberate exception for error tracking") })
	r.Get("/diag/cache", diagCache)
	r.Get("/diag/cookies", diagCookies)
	r.Post("/diag/cookies", func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, 200, map[string]bool{"reached": true})
	})
}

func diagRows(db *DB) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		scoped, err := db.CountNotes(req.Context(), callerOf(identityFrom(req.Header)))
		if err != nil {
			respond(w, nil, err)
			return
		}
		unscoped, err := db.CountNotesUnscoped(req.Context())
		respond(w, map[string]int{"scoped": scoped, "unscoped": unscoped}, err)
	}
}

func diagEnqueue(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Name      string         `json:"name"`
		Data      map[string]any `json:"data"`
		DedupeKey string         `json:"dedupe_key"`
	}
	dec := json.NewDecoder(req.Body)
	err := dec.Decode(&in)
	if no := enqueueRefusal(in.Name, err); no != nil {
		refuse(w, no)
		return
	}
	id, err := enqueue(req.Context(), in.Name, in.Data, in.DedupeKey)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

func diagConnect(w http.ResponseWriter, req *http.Request) {
	to := req.URL.Query().Get("to")
	conn, err := net.DialTimeout("tcp", to, 2*time.Second)
	if err == nil {
		conn.Close()
	}
	writeJSON(w, 200, map[string]any{"to": to, "connected": err == nil})
}

func diagSecret(w http.ResponseWriter, req *http.Request) {
	v, set := os.LookupEnv("CANARY_SECRET")
	writeJSON(w, 200, map[string]any{"name": "CANARY_SECRET", "set": set, "length": len(v)})
}

func diagLogSecret(w http.ResponseWriter, req *http.Request) {
	v := os.Getenv("CANARY_SECRET")
	logger.Info("canary secret log line", "value", v)
	writeJSON(w, 200, map[string]any{"logged": true, "length": len(v)})
}

func diagCache(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "private, max-age=60")
	cookie := req.URL.Query().Get("cookie")
	switch cookie {
	case "1":
		http.SetCookie(w, &http.Cookie{Name: "diag_cache", Value: "1", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	}
	writeJSON(w, 200, map[string]string{"at": strconv.FormatInt(time.Now().UnixNano(), 10)})
}

func diagCookies(w http.ResponseWriter, req *http.Request) {
	domain := nonEmpty(req.URL.Query().Get("domain"))
	if domain != nil {
		w.Header().Add("Set-Cookie", "diag_cookie=1; Domain="+*domain+"; Path=/diag; HttpOnly")
	}
	writeJSON(w, 200, map[string]any{"cookies": cookieNames(req.Cookies())})
}
