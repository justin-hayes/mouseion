package analysis

import (
	"context"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// Classical Analysis updates compare a Book's prepared-definition record with
// its reconciled Reading unit. The target identity is the current definition
// revision and source pin, not an NLP pipeline identity (ADR 0116).

const (
	// ClassicalUpdateAnalyzerName is the analyzer name of a classical update
	// target; its AnalyzerVersion is the interpretation version.
	ClassicalUpdateAnalyzerName      = "classical-preparation"
	classicalUpdateNormalizationName = "classical-source"
)

// classicalUpdateTarget builds the stable target a confirmation carries back.
func classicalUpdateTarget(interpretationVersion, sourceFileSHA256 string, revision int) domain.AnalysisUpdateTarget {
	return domain.AnalysisUpdateTarget{
		AnalyzerName:         ClassicalUpdateAnalyzerName,
		AnalyzerVersion:      interpretationVersion,
		NormalizationProfile: classicalUpdateNormalizationName,
		NormalizationVersion: sourceFileSHA256 + ":" + strconv.Itoa(revision),
	}
}

// classicalUpdateCandidates returns, by source ID, imported classical Books
// whose prepared definition differs from the current Reading unit. A missing
// record is an update; so is a changed source pin or interpretation version. A
// definition revision that changed only curatorial metadata or the translation
// pin gives no offer (ADR 0116).
func (s *Service) classicalUpdateCandidates(ctx context.Context, owner string, sourceIDs []string) (map[string]domain.AnalysisUpdateCandidate, error) {
	candidates := map[string]domain.AnalysisUpdateCandidate{}
	if s == nil || s.store == nil || len(sourceIDs) == 0 {
		return candidates, nil
	}
	rows, err := s.store.ListClassicalAnalysisUpdates(ctx, owner, sourceIDs, domain.ImportedSourceMediaType)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		// The prepared revision is deliberately not compared: a revision that
		// changes only curatorial metadata or the translation pin must not offer
		// an Analysis update. The source pin and interpretation version are the
		// content-bearing identities (ADR 0116).
		if row.PreparedRevision != nil && row.PreparedSourceFileSHA256 != nil && *row.PreparedSourceFileSHA256 == row.SourceFileSHA256 &&
			row.PreparedInterpretationVersion != nil && *row.PreparedInterpretationVersion == row.InterpretationVersion {
			continue
		}
		candidates[row.SourceID] = domain.AnalysisUpdateCandidate{
			PublishedRunID:       row.RunID,
			Target:               classicalUpdateTarget(row.InterpretationVersion, row.SourceFileSHA256, row.Revision),
			LemmaCorrections:     row.Corrections,
			OccurrenceExclusions: row.Exclusions,
		}
	}
	return candidates, nil
}

// submitClassicalAnalysisUpdate revalidates one offered classical update and
// enqueues the ordinary ensure-once preparation job. It reports handled=false
// when the source is not an imported classical source.
func (s *Service) submitClassicalAnalysisUpdate(ctx context.Context, owner, bookID, sourceID, expectedRunID, expectedTarget string) (result domain.AnalysisJobHandle, handled bool, err error) {
	candidates, err := s.classicalUpdateCandidates(ctx, owner, []string{sourceID})
	if err != nil {
		return domain.AnalysisJobHandle{}, false, err
	}
	candidate, ok := candidates[sourceID]
	if !ok {
		// A Book without an offer may be an EPUB source, handled by the existing
		// pipeline path below.
		return domain.AnalysisJobHandle{}, false, nil
	}
	if candidate.PublishedRunID != expectedRunID || candidate.Target.Key() != expectedTarget {
		return domain.AnalysisJobHandle{}, true, ErrAnalysisUpdateChanged
	}
	handle, err := s.SubmitClassicalPreparation(ctx, owner, bookID)
	if err != nil {
		return domain.AnalysisJobHandle{}, true, err
	}
	return domain.AnalysisJobHandle{ID: handle.JobID, DisplayNumber: handle.JobID, JobID: handle.JobID}, true, nil
}
