package api

import (
	"errors"
	"strings"

	"github.com/whisk-run/contract/status"
)

func Terminal(s status.Deploy) bool { return s.Finished() }

func appPath(org, app string) string {
	return "/orgs/" + pathSeg(org) + "/apps/" + pathSeg(app)
}

type sseField struct {
	ends  bool
	holds bool
	data  string
}

func eventField(text string) sseField {
	line := strings.TrimRight(text, "\r")
	rest, holds := strings.CutPrefix(line, "data:")
	return sseField{ends: line == "", holds: holds, data: strings.TrimPrefix(rest, " ")}
}

type deployStop struct {
	done    bool
	refused error
}

func (s *deployStop) Error() string { return "the deploy has finished" }

func stopAfter(done bool, refused error) error {
	if done || refused != nil {
		return &deployStop{done: done, refused: refused}
	}
	return nil
}

func streamEnd(err error) (bool, error) {
	var stop *deployStop
	if errors.As(err, &stop) {
		return stop.done, stop.refused
	}
	return false, err
}
