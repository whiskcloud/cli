package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/minio/minio-go/v7"
)

func TestStoreOutcome(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, "ok"},
		{minio.ErrorResponse{Code: "AccessDenied", StatusCode: http.StatusForbidden}, "denied"},
		{fmt.Errorf("wrapped: %w", minio.ErrorResponse{StatusCode: http.StatusForbidden}), "denied"},
		{minio.ErrorResponse{Code: "NoSuchKey", StatusCode: http.StatusNotFound}, "missing"},
		{errors.New("dial tcp: refused"), "error: dial tcp: refused"},
	} {
		if got := storeOutcome(c.err); got != c.want {
			t.Errorf("storeOutcome(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

func TestStoreAsks(t *testing.T) {
	got := storeAsks(url.Values{"list": {"/"}, "delete": {"d"}, "get": {""}, "put": {"p"}})
	want := []storeAsk{{"put", "p"}, {"delete", "d"}, {"list", "/"}}
	if !slices.Equal(got, want) {
		t.Errorf("storeAsks = %v, want %v", got, want)
	}
}

func TestStoreWholeTellsAFileWrittenOver(t *testing.T) {
	for _, tc := range []struct {
		held    string
		failure error
		whole   bool
	}{
		{storeBody("put"), nil, true},
		{storeBody("over"), nil, false},
		{"", errors.New("not read"), true},
	} {
		if err := storeWhole([]byte(tc.held), tc.failure); (err == nil) != tc.whole {
			t.Errorf("storeWhole(%q, %v) = %v", tc.held, tc.failure, err)
		}
	}
}
