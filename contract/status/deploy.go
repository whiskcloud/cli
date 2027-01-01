package status

import (
	"slices"

	"github.com/whisk-run/contract/over"
)

//whisk:enum
type Deploy string

const (
	DeployQueued         Deploy = "queued"
	DeployBuilding       Deploy = "building"
	DeployRehearsing     Deploy = "rehearsing"
	DeployRestoring      Deploy = "restoring"
	DeploySnapshotting   Deploy = "snapshotting"
	DeployMigrating      Deploy = "migrating"
	DeployStarting       Deploy = "starting"
	DeployHealthChecking Deploy = "health_checking"
	DeploySwitching      Deploy = "switching"
	DeployDraining       Deploy = "draining"
	DeployLive           Deploy = "live"
	DeployFailed         Deploy = "failed"
	DeployRolledBack     Deploy = "rolled_back"
	DeployCancelled      Deploy = "cancelled"
	DeployBlocked        Deploy = "blocked"
	DeploySuperseded     Deploy = "superseded"
)

var deploys = []Deploy{
	DeployQueued, DeployBuilding, DeployRehearsing, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting,
	DeployHealthChecking, DeploySwitching, DeployDraining, DeployLive, DeployFailed,
	DeployRolledBack, DeployCancelled, DeployBlocked, DeploySuperseded,
}

func Deploys() []Deploy { return slices.Clone(deploys) }

func (d Deploy) Valid() bool { return slices.Contains(deploys, d) }

func (d Deploy) Finished() bool {
	switch d {
	case DeployLive, DeployFailed, DeployRolledBack, DeployCancelled, DeployBlocked, DeploySuperseded:
		return true
	case DeployQueued, DeployBuilding, DeployRehearsing, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting,
		DeployHealthChecking, DeploySwitching, DeployDraining:
		return false
	}
	return false
}

func (d Deploy) Reached(to Deploy) bool {
	if d.Finished() || to.Finished() {
		return false
	}
	return slices.Index(deploys, d) >= slices.Index(deploys, to)
}

func (d Deploy) Supersedable() bool {
	switch d {
	case DeployQueued, DeployBuilding, DeployRehearsing, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting, DeployHealthChecking:
		return true
	case DeploySwitching, DeployDraining, DeployLive, DeployFailed, DeployRolledBack,
		DeployCancelled, DeployBlocked, DeploySuperseded:
		return false
	}
	return false
}

func (d Deploy) Running() bool {
	switch d {
	case DeployStarting, DeployHealthChecking, DeploySwitching, DeployDraining, DeployLive:
		return true
	case DeployQueued, DeployBuilding, DeployRehearsing, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployFailed,
		DeployRolledBack, DeployCancelled, DeployBlocked, DeploySuperseded:
		return false
	}
	return false
}

func (d Deploy) Abandoned() bool { return d == DeployCancelled || d == DeploySuperseded }

func Filter(keep func(Deploy) bool) []Deploy {
	return over.Keep(Deploys(), keep)
}

var deployMoves = map[Deploy][]Deploy{
	DeployQueued:         {DeployQueued, DeployBuilding, DeployRehearsing, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeployBuilding:       {DeployQueued, DeployRehearsing, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeployRehearsing:     {DeployQueued, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeployRestoring:      {DeployQueued, DeployRestoring, DeploySnapshotting, DeployMigrating, DeployStarting, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeploySnapshotting:   {DeployQueued, DeploySnapshotting, DeployMigrating, DeployStarting, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeployMigrating:      {DeployQueued, DeployStarting, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeployStarting:       {DeployQueued, DeployHealthChecking, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeployHealthChecking: {DeployQueued, DeploySwitching, DeployFailed, DeployCancelled, DeployBlocked, DeploySuperseded},
	DeploySwitching:      {DeployDraining, DeployLive, DeployFailed, DeploySuperseded},
	DeployDraining:       {DeployLive, DeploySuperseded},
	DeployLive:           {DeploySuperseded},
	DeployBlocked:        {DeployCancelled, DeploySuperseded},
	DeployFailed:         {},
	DeployRolledBack:     {},
	DeployCancelled:      {},
	DeploySuperseded:     {},
}

func (d Deploy) CanMove(to Deploy) bool { return slices.Contains(deployMoves[d], to) }

func (d Deploy) Cancellable() bool { return d.CanMove(DeployCancelled) }
