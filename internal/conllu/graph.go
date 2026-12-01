package conllu

import (
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// enhancedGraph is the part of a native_agdt sentence that basic HEAD and
// DEPREL cannot hold: its unprinted syntax nodes as CoNLL-U empty nodes, and
// the AGDT head of every word, written in DEPS where a head may be an empty
// node. The format gives an empty node no HEAD or DEPREL and allows a HEAD
// only to be a word or 0, so the graph lives in DEPS and a word whose head is
// unprinted takes its nearest printed ancestor as its basic HEAD.
type enhancedGraph struct {
	nodes []emptyNode
	byID  map[string]int
}

// emptyNode is an unprinted node placed after `after` words as `<after>.<k>`.
type emptyNode struct {
	id   string
	node domain.AnalysisExportNode
	// after is the number of printed words before the node.
	after int
}

// newEnhancedGraph places the sentence's unprinted nodes. The source numbers
// printed tokens and nodes in one sequence from 1 and the nodes arrive in that
// order, so a node with source ID n and i nodes before it follows the n-1-i
// words that precede it. An ID that is not a number goes after the last word.
func newEnhancedGraph(s domain.AnalysisExportSentence) *enhancedGraph {
	graph := &enhancedGraph{byID: map[string]int{}}
	perPosition := map[int]int{}
	for i, node := range s.UnprintedNodes {
		after := len(s.Tokens)
		if number, err := strconv.Atoi(node.SourceID); err == nil {
			after = max(0, min(number-1-i, len(s.Tokens)))
		}
		perPosition[after]++
		graph.byID[node.SourceID] = len(graph.nodes)
		graph.nodes = append(graph.nodes, emptyNode{id: strconv.Itoa(after) + "." + strconv.Itoa(perPosition[after]), node: node, after: after})
	}
	return graph
}

// reference names a head the way DEPS does: a word's ID, an empty node's ID,
// or 0 for the root.
func (g *enhancedGraph) reference(headToken *int64, headNode string) string {
	if headToken != nil {
		return strconv.FormatInt(*headToken+1, 10)
	}
	if index, ok := g.byID[headNode]; ok && headNode != "" {
		return g.nodes[index].id
	}
	return "0"
}

// printedAncestor is the ID of the nearest word above an unprinted node, or 0
// when the chain of unprinted heads reaches the root.
func (g *enhancedGraph) printedAncestor(sourceID string) int64 {
	for range len(g.nodes) {
		index, ok := g.byID[sourceID]
		if !ok {
			return 0
		}
		node := g.nodes[index].node
		if node.HeadToken != nil {
			return *node.HeadToken + 1
		}
		if node.HeadNode == "" {
			return 0
		}
		sourceID = node.HeadNode
	}
	return 0
}

// wordDeps is a word's DEPS: its AGDT head and relation, written for every
// word of a sentence that has empty nodes and left `_` otherwise.
func (g *enhancedGraph) wordDeps(token domain.AnalysisExportToken, index int) string {
	if len(g.nodes) == 0 {
		return "_"
	}
	head := "0"
	switch {
	case token.HeadUnprintedNode != "":
		head = g.reference(nil, token.HeadUnprintedNode)
	case token.Head != int64(index):
		head = strconv.FormatInt(token.Head+1, 10)
	}
	return head + ":" + spaceFree(token.Dependency)
}

// nodeLine is the empty-node line of the i-th node: no form or head, and its
// own head and relation in DEPS.
func (g *enhancedGraph) nodeLine(i int) string {
	empty := g.nodes[i]
	deps := g.reference(empty.node.HeadToken, empty.node.HeadNode) + ":" + spaceFree(empty.node.Dependency)
	return strings.Join([]string{empty.id, "_", "_", "_", "_", "_", "_", "_", deps, "_"}, "\t")
}
