//purity:shell

package main

import (
	_ "embed"
	"net/http"
	"strings"
)

//go:embed marker.txt
var marker string

func markerRoute(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(strings.TrimSpace(marker) + "\n"))
}
