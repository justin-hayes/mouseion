package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSetStudyMaterialReadingEvidenceRefusesAnUnparseableMaterial(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}
	require.ErrorIs(t, store.SetStudyMaterialReadingEvidence(context.Background(), uuid.NewString(), "not-a-uuid", "fingerprint"), ErrNotFound)
}

func TestStudyCurrentAnalysesNeedsALanguage(t *testing.T) {
	t.Parallel()
	analyses, err := (&PostgresStore{}).StudyCurrentAnalyses(context.Background(), uuid.NewString(), "")
	require.NoError(t, err)
	require.Empty(t, analyses)
}
