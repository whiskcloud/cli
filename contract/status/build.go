package status

import (
	"slices"

	"github.com/whisk-run/contract/over"
)

//whisk:enum
type Build string

const (
	BuildQueued    Build = "queued"
	BuildRunning   Build = "running"
	BuildSucceeded Build = "succeeded"
	BuildFailed    Build = "failed"
	BuildCancelled Build = "cancelled"
)

var builds = []Build{BuildQueued, BuildRunning, BuildSucceeded, BuildFailed, BuildCancelled}

func Builds() []Build { return slices.Clone(builds) }

var buildMoves = map[Build][]Build{
	BuildQueued:    {BuildRunning, BuildSucceeded, BuildFailed, BuildCancelled},
	BuildRunning:   {BuildRunning, BuildSucceeded, BuildFailed, BuildCancelled},
	BuildSucceeded: {},
	BuildFailed:    {},
	BuildCancelled: {},
}

func (b Build) CanMove(to Build) bool { return slices.Contains(buildMoves[b], to) }

func (b Build) Finished() bool {
	moves, known := buildMoves[b]
	return known && len(moves) == 0
}

func BuildsFinished() []Build {
	return over.Keep(Builds(), Build.Finished)
}
