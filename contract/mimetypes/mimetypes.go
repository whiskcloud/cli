package mimetypes

import (
	"path"
	"strings"
)

func ByName(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if ext == "" {
		return ""
	}
	return byExtension[ext]
}

func Compressible(contentType string) bool {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(contentType)), ";")
	t := strings.TrimSpace(base)
	if t == "application/octet-stream" {
		return false
	}
	if c, ok := compressible[t]; ok {
		return c
	}
	family, sub, _ := strings.Cut(t, "/")
	switch {
	case family == "text", family == "model":
		return true
	case strings.HasSuffix(sub, "+json"), strings.HasSuffix(sub, "+xml"), strings.HasSuffix(sub, "+text"):
		return true
	case strings.Contains(sub, "javascript"):
		return true
	}
	return false
}

func Settle(name, given string) string {
	byName := ByName(name)
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(given)), ";")
	switch strings.TrimSpace(base) {
	case "", "application/octet-stream", "binary/octet-stream", "application/unknown", "text/plain":
		if byName != "" && byName != strings.TrimSpace(base) {
			return byName
		}
	}
	if strings.TrimSpace(given) == "" {
		return "application/octet-stream"
	}
	return given
}
