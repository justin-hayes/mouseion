package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedStudyEvidenceReplacesTheEarlierSeed(t *testing.T) {
	store := NewStore()
	now := time.Now().UTC()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	first := domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{{
			Identity: haus, Kind: domain.StudyEvidenceEncounter, At: now, Surface: "Haus",
		}},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{},
		Forms:     domain.StudyEvidenceForms{},
	}
	store.SeedStudyEvidence(OwnerID, "de", first)

	second := domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{
			{Identity: haus, Kind: domain.StudyEvidenceEncounter, At: now, Surface: "Haus"},
			{Identity: haus, Kind: domain.StudyEvidenceLookup, At: now, Surface: "Haus"},
		},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{},
		Forms:     domain.StudyEvidenceForms{},
	}
	store.SeedStudyEvidence(OwnerID, "de", second)

	got, err := store.StudyEvidence(t.Context(), OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, second.Events, got.Events, "a second seed replaces the first")
}

func TestStudyEvidenceWithoutASeedIsEmpty(t *testing.T) {
	store := NewStore()
	facts, err := store.StudyEvidence(t.Context(), "no-such-owner", "de")
	require.NoError(t, err)
	assert.False(t, facts.HasData())
}
