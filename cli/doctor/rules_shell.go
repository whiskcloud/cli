//purity:shell

package doctor

import (
	"fmt"

	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/graph"
	"github.com/whisk-run/contract/manifest"
)

func readGraphs(r Repo) []graphRead {
	unread := !manifestValid(r)
	if unread {
		return nil
	}
	return lo.Map(r.Manifest.Functions, func(fn manifest.Function, i int) graphRead {
		return readGraph(fn, r.Read(fn.Graph), yamlLine(r.ManifestNode, fmt.Sprintf("/functions/%d/graph", i)))
	})
}

func readGraph(fn manifest.Function, src []byte, line int) graphRead {
	if src == nil {
		return missingGraphRead(fn, line)
	}
	g, err := graph.Parse(src)
	node := &yaml.Node{}
	_ = yaml.Unmarshal(src, node)
	if err != nil {
		return brokenGraphRead(fn, graphProblems(err), node)
	}
	return graphRead{graph: &parsedGraph{Function: fn.Name, File: fn.Graph, Graph: g, Node: node}}
}
