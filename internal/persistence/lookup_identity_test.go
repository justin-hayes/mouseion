package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestLookupIdentityIsTheOccurrencesEffectiveIdentity(t *testing.T) {
	noun := lookupOccurrence{Unit: "unit-1", TokenStart: 10, TokenEnd: 14, Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", Dependency: "obj"}
	speaker := domain.SnapshotStructure{Recorded: true, RoleSpans: []domain.UnitRoleSpan{{UnitID: "unit-1", Role: domain.SourceStructureRoleSpeaker, StartOffset: 8, EndOffset: 16}}}
	corrected := noun
	corrected.CorrectedLemma = "heim"
	excluded := noun
	excluded.Excluded = true
	proper := noun
	proper.UPOS = "PROPN"
	headword := noun
	headword.Language, headword.CanonicalLemma, headword.UPOS, headword.Headword = "grc", "δεω2", "VERB", "δέω"
	movedHeadword := headword
	movedHeadword.CorrectedLemma = "δεω"
	inPerson := noun
	inPerson.InPersonEntity = true
	correctedInPerson := corrected
	correctedInPerson.InPersonEntity = true

	tests := []struct {
		name      string
		structure domain.SnapshotStructure
		occ       lookupOccurrence
		want      *domain.LookupIdentity
	}{
		{"an ordinary word keeps the analyzer's identity", domain.SnapshotStructure{}, noun, &domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}},
		{"a confirmed correction moves it to the corrected lemma", domain.SnapshotStructure{}, corrected, &domain.LookupIdentity{Language: "de", CanonicalLemma: "heim", UPOS: "NOUN"}},
		{"an excluded occurrence has no identity", domain.SnapshotStructure{}, excluded, nil},
		{"a proper noun is no word", domain.SnapshotStructure{}, proper, nil},
		{"a speaker label is no word", speaker, noun, nil},
		{"a speaker label of another unit does not matter", domain.SnapshotStructure{Recorded: true, RoleSpans: []domain.UnitRoleSpan{{UnitID: "unit-2", Role: domain.SourceStructureRoleSpeaker, StartOffset: 8, EndOffset: 16}}}, noun, &domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}},
		{"a speaker label wins over a correction", speaker, corrected, nil},
		{"a person name without a correction has no word", domain.SnapshotStructure{}, inPerson, nil},
		{"a correction restores a word inside a person entity", domain.SnapshotStructure{}, correctedInPerson, &domain.LookupIdentity{Language: "de", CanonicalLemma: "heim", UPOS: "NOUN"}},
		{"an imported classical word carries its citation headword", domain.SnapshotStructure{}, headword, &domain.LookupIdentity{Language: "grc", CanonicalLemma: "δεω2", UPOS: "VERB", Headword: "δέω"}},
		{"a corrected classical word has no analyzer headword", domain.SnapshotStructure{}, movedHeadword, &domain.LookupIdentity{Language: "grc", CanonicalLemma: "δεω", UPOS: "VERB"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lookupIdentity(tt.structure, tt.occ)

			if tt.want == nil {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, *tt.want, *got)
		})
	}
}
