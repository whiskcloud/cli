package status

import (
	"encoding/json"
	"flag"
	"os"
	"testing"
)

var update = flag.Bool("update", false, "rewrite deploy.json")

func TestDeployJSONIsCurrent(t *testing.T) {
	want, err := json.MarshalIndent(map[string]any{
		"statuses":     Deploys(),
		"finished":     Filter(Deploy.Finished),
		"supersedable": Filter(Deploy.Supersedable),
		"cancellable":  Filter(Deploy.Cancellable),
		"moves":        deployMoves,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if *update {
		if err := os.WriteFile("deploy.json", want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile("deploy.json")
	if err != nil || string(got) != string(want) {
		t.Fatalf("deploy.json is stale: run go test ./status -update")
	}
}

func TestEveryDeployEitherFinishesOrMovesOn(t *testing.T) {
	for _, d := range Deploys() {
		if !d.Valid() {
			t.Errorf("%s is listed but not valid", d)
		}
		if d.Finished() && d.Supersedable() {
			t.Errorf("%s is both finished and supersedable", d)
		}
	}
	if Deploy("nonsense").Valid() || Deploy("nonsense").Finished() {
		t.Error("an unknown status is neither valid nor finished")
	}
}

func TestDeployMoves(t *testing.T) {
	for _, c := range []struct {
		from, to Deploy
		want     bool
	}{
		{DeployQueued, DeployBuilding, true},
		{DeployBuilding, DeploySnapshotting, true},
		{DeployQueued, DeployStarting, true},
		{DeploySnapshotting, DeployMigrating, true},
		{DeployMigrating, DeploySnapshotting, false},
		{DeployHealthChecking, DeployStarting, false},
		{DeployLive, DeployHealthChecking, false},
		{DeployStarting, DeployQueued, true},
		{DeploySwitching, DeployQueued, false},
		{DeployRestoring, DeployRestoring, true},
		{DeployMigrating, DeployMigrating, false},
		{DeployHealthChecking, DeployCancelled, true},
		{DeploySwitching, DeployCancelled, false},
		{DeployDraining, DeployCancelled, false},
		{DeployLive, DeployCancelled, false},
		{DeploySwitching, DeployFailed, true},
		{DeployDraining, DeployFailed, false},
		{DeploySwitching, DeployLive, true},
		{DeployDraining, DeployLive, true},
		{DeployHealthChecking, DeployLive, false},
		{DeployLive, DeploySuperseded, true},
		{DeployBlocked, DeploySuperseded, true},
		{DeployBlocked, DeployStarting, false},
		{DeployCancelled, DeployFailed, false},
		{DeploySuperseded, DeployLive, false},
		{DeployFailed, DeployQueued, false},
	} {
		if got := c.from.CanMove(c.to); got != c.want {
			t.Errorf("%s to %s = %v, want %v", c.from, c.to, got, c.want)
		}
	}
	for _, d := range Deploys() {
		moves, listed := deployMoves[d]
		if !listed {
			t.Errorf("%s has no row in the moves table", d)
		}
		for _, to := range moves {
			if !to.Valid() {
				t.Errorf("%s moves to %q, which is no status", d, to)
			}
		}
		if (d.Supersedable() || d == DeployBlocked) != d.Cancellable() {
			t.Errorf("%s: supersedable %v, cancellable %v", d, d.Supersedable(), d.Cancellable())
		}
		if d.Supersedable() && !d.CanMove(DeploySuperseded) {
			t.Errorf("%s is supersedable and cannot move to superseded", d)
		}
		if !d.Finished() && !d.CanMove(DeployFailed) && d != DeployDraining {
			t.Errorf("%s is unfinished and cannot fail", d)
		}
		if d.Finished() && d != DeployLive && d != DeployBlocked && len(moves) != 0 {
			t.Errorf("%s is finished and moves on to %v", d, moves)
		}
	}
}

func TestReached(t *testing.T) {
	for _, tc := range []struct {
		at, to Deploy
		want   bool
	}{
		{DeploySwitching, DeployHealthChecking, true},
		{DeploySwitching, DeploySwitching, true},
		{DeployDraining, DeploySwitching, true},
		{DeployDraining, DeployHealthChecking, true},
		{DeployHealthChecking, DeploySwitching, false},
		{DeployStarting, DeployHealthChecking, false},
		{DeployQueued, DeployHealthChecking, false},
		{DeployLive, DeployDraining, false},
		{DeployFailed, DeployHealthChecking, false},
		{DeploySwitching, DeployLive, false},
	} {
		if got := tc.at.Reached(tc.to); got != tc.want {
			t.Errorf("%s reached %s = %v, want %v", tc.at, tc.to, got, tc.want)
		}
	}
	for _, at := range Deploys() {
		for _, to := range Deploys() {
			if to != DeployQueued && at.Reached(to) && at != to && at.CanMove(to) {
				t.Errorf("%s has reached %s and may still move to it", at, to)
			}
		}
	}
}
