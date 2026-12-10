package persistence

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/require"
)

// TestEffectiveStudyTokenAppliesTheLearnersDecision holds the tokens Idiom
// matching reads: an excluded occurrence matches nothing, and a confirmed Lemma
// correction supplies the lemma while the analyzed syntax stays.
func TestEffectiveStudyTokenAppliesTheLearnersDecision(t *testing.T) {
	analyzed := analyzer.Token{Surface: "gab", CanonicalLemma: "geben", UPOS: "VERB", Dependency: "root", Head: 2}

	t.Run("a confirmed correction replaces the lemma and keeps the syntax", func(t *testing.T) {
		decisions := map[[2]int64]sqlcgen.ListStudySentenceDecisionsRow{
			{1, 0}: {DecisionLemma: pgtype.Text{String: "geben", Valid: true}},
		}
		token := effectiveStudyToken(analyzed, decisions, 1, 0)

		require.Equal(t, analyzer.Token{
			Surface: "gab", CanonicalLemma: "geben", UPOS: "VERB", Dependency: "root", Head: 2,
		}, token)
	})

	t.Run("an excluded occurrence matches nothing", func(t *testing.T) {
		decisions := map[[2]int64]sqlcgen.ListStudySentenceDecisionsRow{
			{1, 0}: {DecisionExcluded: true},
		}
		require.Equal(t, analyzer.Token{}, effectiveStudyToken(analyzed, decisions, 1, 0))
	})

	t.Run("a token with no decision is unchanged", func(t *testing.T) {
		require.Equal(t, analyzed, effectiveStudyToken(analyzed, nil, 1, 0))
	})
}
