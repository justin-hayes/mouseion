package webapp

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
)

const (
	// classicalGenerationFailedTitle is the Activity entry title and Book detail
	// notice heading for a failed device-file generation.
	classicalGenerationFailedTitle = "Couldn't make the device file"
	// classicalGenerationRetrySubmittedMessage confirms a retry that queued a
	// generation job.
	classicalGenerationRetrySubmittedMessage = "Device file retry submitted."
	// classicalGenerationRetryFailedMessage refuses a retry without a known
	// cause, as Retry does for analysis.
	classicalGenerationRetryFailedMessage = "The device file could not be retried."
	// classicalGenerationNothingQueuedMessage reports a retry that queued
	// nothing because the Book had nothing to make a device file from.
	classicalGenerationNothingQueuedMessage = "No device file was queued."
	// classicalGenerationAlreadyCurrentMessage reports that Retry found the
	// published analysis's file already current, so nothing was replaced.
	classicalGenerationAlreadyCurrentMessage = "The device file is already current."
	// classicalGenerationWithdrawnMessage reports the withdrawn definition in
	// plain words. The stable code stays under Technical details.
	classicalGenerationWithdrawnMessage = "No device file can be made: the definition was withdrawn."
)

// classicalGenerationRetryURL re-enqueues a failed device-file generation. It
// is Book-scoped, so both Activity's per-entry Retry and Book detail's notice
// can post it.
func classicalGenerationRetryURL(bookID string) string {
	return "/reading/books/" + url.PathEscape(bookID) + "/retry-device-file"
}

// classicalGenerationFailureReason is the learner-readable reason a failed
// generation adds under its title. Stable codes stay in Technical details.
func classicalGenerationFailureReason(code domain.BookPreparationCode) string {
	switch code {
	case domain.BookPreparationCodeClassicalGenerationMismatch:
		return "The text no longer matches the published analysis, so no device file was made."
	case domain.BookPreparationCodeDefinitionWithdrawn:
		return "This Book's definition was withdrawn, so no device file can be made."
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
		domain.BookPreparationCodeClassicalGenerationFailed,
		domain.BookPreparationCodeAnalysisFailed,
		domain.BookPreparationCodeDependencyParsingUnavailable,
		domain.BookPreparationCodeAnalysisInterrupted:
	}
	return "The device file could not be made."
}

// retryDeviceFile re-enqueues generation for a failed device file. On a
// withdrawn definition nothing is written and the stable definition_withdrawn
// code is reported.
func (h *Handler) retryDeviceFile(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	bookID := r.PathValue("id")
	handle, err := h.services.Analysis.RetryClassicalGeneration(r.Context(), user(r).ID, bookID)
	switch {
	case err == nil && handle.Queued:
		bookActionRedirect(w, r, bookID, "message", classicalGenerationRetrySubmittedMessage)
	case err == nil && handle.Current:
		bookActionRedirect(w, r, bookID, "message", classicalGenerationAlreadyCurrentMessage)
	case err == nil:
		bookActionRedirect(w, r, bookID, "error", classicalGenerationNothingQueuedMessage)
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, analysis.ErrWithdrawnClassicalDefinition):
		bookActionRedirect(w, r, bookID, "error", classicalGenerationWithdrawnMessage)
	default:
		bookActionRedirect(w, r, bookID, "error", classicalGenerationRetryFailedMessage)
	}
}
