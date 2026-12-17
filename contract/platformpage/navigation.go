package platformpage

import (
	"net/http"
	"strings"
)

func Navigation(method, secFetchMode, accept string) bool {
	return secFetchMode == "navigate" || (method == http.MethodGet && strings.Contains(accept, "text/html"))
}

func WantsPage(method, secFetchMode, accept string) bool {
	return Navigation(method, secFetchMode, accept) && !strings.Contains(accept, "application/json")
}

func Navigated(r *http.Request) bool {
	return r != nil && Navigation(r.Method, r.Header.Get("Sec-Fetch-Mode"), r.Header.Get("Accept"))
}

func PageWanted(r *http.Request) bool {
	return r != nil && WantsPage(r.Method, r.Header.Get("Sec-Fetch-Mode"), r.Header.Get("Accept"))
}
