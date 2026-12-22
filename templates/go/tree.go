package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/minio/minio-go/v7"
)

type treeIndex map[string]string

var treeName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func validTreeFile(tree, file string) bool {
	return treeName.MatchString(tree) && file != "." && path.Clean(file) == file && filepath.IsLocal(filepath.FromSlash(file)) && !strings.HasPrefix(file, "..")
}

func treePath(dir, rel string) (string, error) {
	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("the tree index names %q, which is outside the tree", rel)
	}
	return filepath.Join(dir, local), nil
}

func changedFiles(from, to treeIndex) []string {
	return namesWhere(from, func(rel string) bool { return to[rel] != from[rel] })
}

func droppedFiles(from, to treeIndex) []string {
	return namesWhere(from, func(rel string) bool {
		_, kept := to[rel]
		return !kept
	})
}

func namesWhere(index treeIndex, wanted func(rel string) bool) []string {
	names := slices.Sorted(maps.Keys(index))
	return slices.Collect(func(yield func(string) bool) {
		for _, rel := range names {
			if wanted(rel) && !yield(rel) {
				return
			}
		}
	})
}

func decodeIndex(body []byte, readErr error) (treeIndex, error) {
	if minio.ToErrorResponse(readErr).Code == "NoSuchKey" {
		return treeIndex{}, nil
	}
	if readErr != nil {
		return nil, readErr
	}
	var out treeIndex
	return out, json.Unmarshal(body, &out)
}
