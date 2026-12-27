package webapp

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyFormsReadKey carries a studyFormsRead in a request's context.
type studyFormsReadKey struct{}

// studyFormsRead is the Corpus surface forms one Study page render has read,
// by identity. Today applies the Study frequency floor (ADR 0160, decision 5:
// only new words are affected) to the words taken but not introduced, and uses
// frequency evidence for the Production band (ADR 0192 §3). Each read walks
// those words' Corpus forms, the page's heaviest statement on a large library
// (#2707). Reading each word's forms once keeps the page within its
// database-work budget. read records every identity asked for, so a word with
// no forms is not read again either.
type studyFormsRead struct {
	owner, language string
	read            map[domain.StudyItem][]string
}

// withStudyFormsRead lets the Study frequency floor reads under ctx share one
// read of each word's forms for owner and language. Install it only once the
// request has made its corrections: a correction changes a word's forms.
func withStudyFormsRead(ctx context.Context, owner, language string) context.Context {
	return context.WithValue(ctx, studyFormsReadKey{}, &studyFormsRead{
		owner: owner, language: canonicalization.NormalizeLanguage(language), read: map[domain.StudyItem][]string{},
	})
}

// studyFrequencyStore is the Study frequency floor's reads (ADR 0160): the
// language's table and the Corpus surface forms of the identities it checks.
// Helpers that only apply the floor take it.
type studyFrequencyStore interface {
	ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
	StudyFrequencyTable(language string) domain.StudyFrequencyTable
}

// studyFrequencyFormsStore is the Frequency forms and Book Lookups surfaces'
// seam: the Study frequency floor's reads and which of the words it checks the
// learner already has in study (ADR 0160). The Study store embeds it, so wiring
// still passes one value (ADR 0088).
type studyFrequencyFormsStore interface {
	studyFrequencyStore
	// StudyWordsInStudy reports which of the given words the learner has Study
	// progress in, without reading the language's other words.
	StudyWordsInStudy(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error)
}

// studyFrequencyForms reads the Corpus forms of identities, as
// ListStudyFrequencyForms does, reading only those words the request has not
// read already when the context shares a studyFormsRead for owner and language.
func (h *Handler) studyFrequencyForms(ctx context.Context, store studyFrequencyStore, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	shared, ok := ctx.Value(studyFormsReadKey{}).(*studyFormsRead)
	if !ok || shared.owner != owner || shared.language != canonicalization.NormalizeLanguage(language) {
		return store.ListStudyFrequencyForms(ctx, owner, language, identities)
	}
	var missing []domain.StudyItem
	for _, identity := range identities {
		if _, done := shared.read[identity]; !done {
			missing = append(missing, identity)
		}
	}
	if len(missing) > 0 {
		forms, err := store.ListStudyFrequencyForms(ctx, owner, language, missing)
		if err != nil {
			return nil, err
		}
		for _, identity := range missing {
			shared.read[identity] = forms[identity]
		}
	}
	forms := make(map[domain.StudyItem][]string, len(identities))
	for _, identity := range identities {
		if read := shared.read[identity]; read != nil {
			forms[identity] = read
		}
	}
	return forms, nil
}
