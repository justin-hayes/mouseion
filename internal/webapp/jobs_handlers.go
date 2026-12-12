package webapp

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

func (h *Handler) retryJob(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err = h.services.Analysis.Retry(r.Context(), user(r).ID, id); err != nil {
		if errors.Is(err, domain.ErrAnalysisJobNotFound) {
			http.NotFound(w, r)
			return
		}
		activityRedirectWithMessage(w, r, "error", "This analysis is not available for retry.")
		return
	}
	activityRedirectWithMessage(w, r, "message", "Analysis retry submitted.")
}

func (h *Handler) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err = h.services.Analysis.Cancel(r.Context(), user(r).ID, id); err != nil {
		if errors.Is(err, domain.ErrAnalysisJobNotFound) {
			http.NotFound(w, r)
			return
		}
		activityRedirectWithMessage(w, r, "error", "This analysis could not be cancelled.")
		return
	}
	activityRedirectWithMessage(w, r, "message", "Analysis cancelled.")
}

// bookPreparationKindLabel is the learner-facing name of one Book preparation
// kind. An analysis row shows its number beside the label where it has one.
func bookPreparationKindLabel(kind domain.BookPreparationKind) string {
	switch kind {
	case domain.BookPreparationKindClassical:
		return "Classical preparation"
	case domain.BookPreparationKindEPUBAcquisition:
		return "EPUB acquisition"
	case domain.BookPreparationKindAnalysis:
		return "Analysis"
	case domain.BookPreparationKindClassicalGeneration:
		return "Device file"
	default:
		return "Book preparation"
	}
}

// jobLifecycleLabel is the one learner-facing word for the shared lifecycle
// state, the Status column of Activity's Technical details.
func jobLifecycleLabel(state domain.JobLifecycleState) string {
	switch state {
	case domain.JobLifecycleRunning:
		return "Running"
	case domain.JobLifecycleCompleted:
		return "Completed"
	case domain.JobLifecycleFailed:
		return "Failed"
	case domain.JobLifecycleCancelled:
		return "Cancelled"
	case domain.JobLifecycleQueued:
	}
	return "Queued"
}

// analysisFailureSentence derives the learner-facing sentence from the stable
// failure code. An empty code is a run that failed before codes were recorded;
// it still reads as a completed attempt with a sensible generic sentence.
func analysisFailureSentence(code domain.BookPreparationCode) string {
	switch code {
	case domain.BookPreparationCodeDependencyParsingUnavailable:
		return "Analysis failed because dependency parsing is unavailable."
	case domain.BookPreparationCodeAnalysisInterrupted:
		return "The analysis was interrupted."
	case domain.BookPreparationCodeNone, domain.BookPreparationCodeCatalogEntryMissing,
		domain.BookPreparationCodeSourceDownloadFailed, domain.BookPreparationCodeSourcePinMismatch,
		domain.BookPreparationCodeSourceOversize, domain.BookPreparationCodeSourceLayerUnknown,
		domain.BookPreparationCodeSourceFormatUnknown, domain.BookPreparationCodeSourceAdapterRefused,
		domain.BookPreparationCodeSourceReadFailed, domain.BookPreparationCodeSourceMalformed,
		domain.BookPreparationCodeSourceUnknownPOS, domain.BookPreparationCodeInterpretationUnknown,
		domain.BookPreparationCodeSentenceUnassigned, domain.BookPreparationCodeSentenceAmbiguous,
		domain.BookPreparationCodeCitationRangeEmpty, domain.BookPreparationCodeOpeningMissing,
		domain.BookPreparationCodeLibraryFileMissing, domain.BookPreparationCodeEPUBImportFailed,
		domain.BookPreparationCodeClassicalWithdrawn,
		domain.BookPreparationCodeClassicalCatalogLegacyRows,
		domain.BookPreparationCodeClassicalFailed,
		domain.BookPreparationCodeClassicalGenerationMismatch,
		domain.BookPreparationCodeClassicalGenerationFailed,
		domain.BookPreparationCodeDefinitionWithdrawn, domain.BookPreparationCodeAnalysisFailed:
	}
	return "Analysis failed."
}

// analysisFailureReason is the one-sentence reason a code adds after a status
// label. It is empty for a generic failure.
func analysisFailureReason(code domain.BookPreparationCode) string {
	switch code {
	case domain.BookPreparationCodeDependencyParsingUnavailable:
		return "Dependency parsing is unavailable."
	case domain.BookPreparationCodeAnalysisInterrupted:
		return "The analysis was interrupted."
	case domain.BookPreparationCodeNone, domain.BookPreparationCodeCatalogEntryMissing,
		domain.BookPreparationCodeSourceDownloadFailed, domain.BookPreparationCodeSourcePinMismatch,
		domain.BookPreparationCodeSourceOversize, domain.BookPreparationCodeSourceLayerUnknown,
		domain.BookPreparationCodeSourceFormatUnknown, domain.BookPreparationCodeSourceAdapterRefused,
		domain.BookPreparationCodeSourceReadFailed, domain.BookPreparationCodeSourceMalformed,
		domain.BookPreparationCodeSourceUnknownPOS, domain.BookPreparationCodeInterpretationUnknown,
		domain.BookPreparationCodeSentenceUnassigned, domain.BookPreparationCodeSentenceAmbiguous,
		domain.BookPreparationCodeCitationRangeEmpty, domain.BookPreparationCodeOpeningMissing,
		domain.BookPreparationCodeLibraryFileMissing, domain.BookPreparationCodeEPUBImportFailed,
		domain.BookPreparationCodeClassicalWithdrawn,
		domain.BookPreparationCodeClassicalCatalogLegacyRows,
		domain.BookPreparationCodeClassicalFailed,
		domain.BookPreparationCodeClassicalGenerationMismatch,
		domain.BookPreparationCodeClassicalGenerationFailed,
		domain.BookPreparationCodeDefinitionWithdrawn, domain.BookPreparationCodeAnalysisFailed:
	}
	return ""
}

// bookPreparationFailureReason is the learner-readable reason a failed row
// adds under its stable code. It is the reason Reading already explains for
// the same failure: the analysis sentence for an analysis run, and the shared
// classical or EPUB acquisition label for the preparation kinds, reusing the
// domain's own stage-to-state classification so the wording cannot drift. An
// unrecognised stage or kind adds no reason rather than a new one.
func bookPreparationFailureReason(job domain.BookPreparationJob) string {
	if job.Lifecycle != domain.JobLifecycleFailed {
		return ""
	}
	if job.Kind == domain.BookPreparationKindClassicalGeneration {
		return classicalGenerationFailureReason(job.Code)
	}
	signals := domain.AnalysisSignals{}
	switch job.Kind {
	case domain.BookPreparationKindClassical:
		signals.ClassicalPreparation = &domain.ClassicalPreparationStatus{Stage: job.Stage, Code: job.Code}
	case domain.BookPreparationKindEPUBAcquisition:
		signals.EPUBAcquisition = &domain.EPUBAcquisitionStatus{Stage: job.Stage, Code: job.Code}
	case domain.BookPreparationKindAnalysis:
		return analysisFailureSentence(job.Code)
	case domain.BookPreparationKindClassicalGeneration:
		return ""
	default:
		return ""
	}
	classification := domain.ClassifyBookEvidence(signals, false, "")
	if view, ok := classicalPreparationForClassification(classification); ok {
		return view.Label
	}
	if classification.Acquisition.Applies() {
		return epubAcquisitionViewFor(classification).Label
	}
	return ""
}
