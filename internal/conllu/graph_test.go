package conllu

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmptyNodesFollowTheWordsBeforeThemInSourceOrder(t *testing.T) {
	// Source IDs: 1 printed, 2 node, 3 node, 4 printed, 5 printed, 6 node, 7 node chain end.
	var out strings.Builder
	w := NewWriter(&out)
	require.NoError(t, w.Header(domain.AnalysisExportHeader{Language: "grc", AnalyzerName: ancientgreek.ImportAnalyzerName, SyntaxState: "native_agdt"}))
	require.NoError(t, w.Sentence(domain.AnalysisExportSentence{
		UnitID: "u", Text: "a b c",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "a", Dependency: "SBJ", HeadUnprintedNode: "2", Head: 0},
			{Surface: "b", Dependency: "ATR", Head: 2},
			{Surface: "c", Dependency: "AuxK", Head: 2},
		},
		UnprintedNodes: []domain.AnalysisExportNode{
			{SourceID: "2", Dependency: "PRED", HeadNode: "6"},
			{SourceID: "3", Dependency: "OBJ", HeadToken: new(int64(1))},
			{SourceID: "6", Dependency: "PRED"},
		},
	}))
	var ids, deps []string
	for line := range strings.SplitSeq(out.String(), "\n") {
		if columns := strings.Split(line, "\t"); len(columns) == 10 {
			ids = append(ids, columns[0])
			deps = append(deps, columns[6]+" "+columns[7]+" "+columns[8])
		}
	}
	t.Run("empty nodes sit after the word before them", func(t *testing.T) {
		require.Equal(t, []string{"1", "1.1", "1.2", "2", "3", "3.1"}, ids)
	})
	t.Run("heads, relations and the enhanced graph follow the printed ancestor rule", func(t *testing.T) {
		require.Equal(t, []string{
			"0 SBJ 1.1:SBJ", // the chain 2 -> 6 ends at the root
			"_ _ 3.1:PRED",
			"_ _ 2:OBJ",
			"3 ATR 3:ATR",   // head ordinal 2 is word 3
			"0 AuxK 0:AuxK", // its own ordinal: the root
			"_ _ 0:PRED",
		}, deps)
	})
	t.Run("an imported Greek analysis carries the source notice", func(t *testing.T) {
		require.Contains(t, out.String(), "# notice = Ancient Greek text and annotation")
	})
}

func TestNumericSourceIDsGoPastNine(t *testing.T) {
	graph := newEnhancedGraph(domain.AnalysisExportSentence{
		Tokens:         make([]domain.AnalysisExportToken, 3),
		UnprintedNodes: []domain.AnalysisExportNode{{SourceID: "4", Dependency: "PRED"}, {SourceID: "10", Dependency: "OBJ"}, {SourceID: "x", Dependency: "ATR"}},
	})
	var ids []string
	for _, node := range graph.nodes {
		ids = append(ids, node.id)
	}
	// Node 4 follows the three words before it, 10 goes after the last word,
	// and an ID that is not a number goes last.
	assert.Equal(t, []string{"3.1", "3.2", "3.3"}, ids)
}

func TestPrintedAncestorStopsOnACycle(t *testing.T) {
	graph := newEnhancedGraph(domain.AnalysisExportSentence{
		Tokens:         make([]domain.AnalysisExportToken, 1),
		UnprintedNodes: []domain.AnalysisExportNode{{SourceID: "2", Dependency: "A", HeadNode: "3"}, {SourceID: "3", Dependency: "B", HeadNode: "2"}},
	})
	for name, source := range map[string]string{"a cycle": "2", "an unknown node": "missing"} {
		t.Run(name+" has no printed ancestor", func(t *testing.T) {
			require.Zero(t, graph.printedAncestor(source))
		})
	}
}
