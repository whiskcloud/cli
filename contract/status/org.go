package status

import (
	"slices"
	"time"
)

//whisk:enum
type Org string

const (
	OrgPending   Org = "pending"
	OrgActive    Org = "active"
	OrgFrozen    Org = "frozen"
	OrgShredding Org = "shredding"
	OrgShredded  Org = "shredded"
)

var orgs = []Org{OrgPending, OrgActive, OrgFrozen, OrgShredding, OrgShredded}

func Orgs() []Org { return slices.Clone(orgs) }

func (o Org) Valid() bool { return slices.Contains(orgs, o) }

//whisk:enum
type App string

const (
	AppActive   App = "active"
	AppSleeping App = "sleeping"
	AppStopped  App = "stopped"
	AppDeleted  App = "deleted"
)

var apps = []App{AppActive, AppSleeping, AppStopped, AppDeleted}

func (a App) Follows(to App, decided, at time.Time) bool {
	if a == AppDeleted || !to.Valid() {
		return false
	}
	return decided.IsZero() || !at.Truncate(time.Second).Before(decided.Truncate(time.Second))
}

func Apps() []App { return slices.Clone(apps) }

func (a App) Valid() bool { return slices.Contains(apps, a) }

//whisk:enum
type Node string

const (
	NodeProvisioning Node = "provisioning"
	NodeReady        Node = "ready"
	NodeDraining     Node = "draining"
	NodeDown         Node = "down"
)

var nodes = []Node{NodeProvisioning, NodeReady, NodeDraining, NodeDown}

//whisk:enum
type NodeEvent string

const (
	NodeHello   NodeEvent = "hello"
	NodeSeen    NodeEvent = "seen"
	NodeSilent  NodeEvent = "silent"
	NodeDrain   NodeEvent = "drain"
	NodeUndrain NodeEvent = "undrain"
)

type NodeFacts struct {
	Draining     bool
	FailoverOpen bool
	Serves       bool
}

func NextNode(n Node, f NodeFacts, ev NodeEvent) (Node, bool) {
	switch ev {
	case NodeHello, NodeSeen:
		switch {
		case n == NodeDown && f.FailoverOpen:
			return n, f.Draining
		case n == NodeDown, n == NodeProvisioning && ev == NodeHello:
			return nodeUp(f.Draining), f.Draining
		}
		return n, f.Draining
	case NodeSilent:
		if n == NodeReady || (n == NodeDraining && f.Serves) {
			return NodeDown, f.Draining
		}
		return n, f.Draining
	case NodeDrain:
		if n == NodeReady || n == NodeProvisioning {
			return NodeDraining, true
		}
		return n, true
	case NodeUndrain:
		if n == NodeDraining {
			return NodeReady, false
		}
		return n, false
	}
	return n, f.Draining
}

func nodeUp(draining bool) Node {
	if draining {
		return NodeDraining
	}
	return NodeReady
}

func Nodes() []Node { return slices.Clone(nodes) }

func (n Node) Valid() bool { return slices.Contains(nodes, n) }
