package api

import (
	"github.com/whisk-run/contract/apitypes"
)

type PackageFinding = apitypes.PackageFinding

type PackageReach = apitypes.PackageReach

const (
	ReachCalled    = apitypes.ReachCalled
	ReachNotCalled = apitypes.ReachNotCalled
	ReachUnknown   = apitypes.ReachUnknown
)

type PackageCounts = apitypes.PackageCounts

type PackageScan = apitypes.PackageScan

type Packages = apitypes.Packages

func packagesPath(org, app string) string { return appPath(org, app) + "/packages" }

type Lockfile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type PackageCheck struct {
	Counts   PackageCounts    `json:"counts"`
	Findings []PackageFinding `json:"findings"`
}
