package studyrules

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ProductionEligibilityStore is what a word's Production eligibility reads: the
// language's Production choices, its frequency table and the identity's Corpus
// forms. Both store adapters satisfy it, and the web app passes its wrapper
// keeping the request's shared reads.
type ProductionEligibilityStore interface {
	ListStudyProductionChoices(ctx context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error)
	StudyFrequencyTable(language string) domain.StudyFrequencyTable
	ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
}

// ProductionEligibility reads the word's Production circumstances: its latest
// Production choice, or when it has none its language frequency. A non-empty
// choice decides without reading the table or forms. A language with no
// frequency table reads no forms and has zero mass. Every store error is
// returned (ADR 0192 §2, §3).
func ProductionEligibility(ctx context.Context, store ProductionEligibilityStore, owner, language string, identity domain.StudyItem) (domain.StudyProductionEligibility, error) {
	choices, err := store.ListStudyProductionChoices(ctx, owner, language)
	if err != nil {
		return domain.StudyProductionEligibility{}, err
	}
	if choice := choices[identity]; choice != "" {
		return domain.StudyProductionEligibility{Choice: choice}, nil
	}
	table := store.StudyFrequencyTable(language)
	if table == nil {
		return domain.StudyProductionEligibility{}, nil
	}
	forms, err := store.ListStudyFrequencyForms(ctx, owner, language, []domain.StudyItem{identity})
	if err != nil {
		return domain.StudyProductionEligibility{}, err
	}
	return domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(identity, forms[identity], table),
	}, nil
}
