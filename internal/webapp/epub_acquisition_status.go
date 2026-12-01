package webapp

import "github.com/justin-hayes/mouseion/internal/domain"

// EPUB acquisition failure labels name the reason Reading shows. They never
// carry a stable code or a raw error.
const (
	epubAcquisitionInProgressLabel     = classicalAnalysisIncompleteLabel
	epubAcquisitionEntryMissingLabel   = "Push this Book from Calibre to prepare it."
	epubAcquisitionDownloadFailedLabel = "The EPUB could not be downloaded."
	epubAcquisitionFileMissingLabel    = "The pushed file is no longer on this server."
	epubAcquisitionOversizeLabel       = "The EPUB is too large to store."
	epubAcquisitionFormatLabel         = "The catalog file is not a usable EPUB."
	epubAcquisitionImportFailedLabel   = "The EPUB could not be imported."

	epubAcquisitionRetryLabel = "Retry"

	// epubPreparationConfirmation is the one plain confirmation Add, Move to
	// To Read and Retry return while EPUB preparation runs. The pushed file is
	// already on the server, so nothing is downloaded.
	epubPreparationConfirmation = "Preparing the text for reading."
)

// epubAcquisitionView is the one presentation of a Book's latest failed EPUB
// acquisition. It applies only while no analysis is in effect.
type epubAcquisitionView struct {
	Label      string
	Recovery   string
	Actionable bool
	InProgress bool
}

// epubAcquisitionFor returns the Book's acquisition failure presentation, or
// ok=false for a Book with no applicable failure. A pushed Book's pending
// Library file is prepared whatever its disposition, so its failure presents
// on every Book in Reading.
func epubAcquisitionFor(book domain.MyBook) (epubAcquisitionView, bool) {
	if view, ok := pendingLibraryFileAcquisitionFor(book); ok {
		return view, true
	}
	if book.Disposition != domain.BookDispositionToRead {
		// A failed acquisition only exists on a Book the learner chose to read;
		// a stale row never presents on a Book with another disposition.
		return epubAcquisitionView{}, false
	}
	classification := book.Classification()
	if !classification.Acquisition.Applies() {
		return epubAcquisitionView{}, false
	}
	return epubAcquisitionViewFor(classification), true
}

// pendingLibraryFileAcquisitionFor returns the failure presentation of a
// pushed Book's pending Library file, or ok=false when none applies.
func pendingLibraryFileAcquisitionFor(book domain.MyBook) (epubAcquisitionView, bool) {
	acquisition, recovery := book.PendingLibraryFileAcquisition()
	if !acquisition.Applies() {
		return epubAcquisitionView{}, false
	}
	return epubAcquisitionViewFor(domain.BookEvidenceClassification{Acquisition: acquisition, Recovery: recovery}), true
}

// pendingLibraryFileRetry reports a Book whose pushed Library file failed to
// prepare and can be retried from the kept file, whatever its disposition.
func pendingLibraryFileRetry(book domain.MyBook) bool {
	view, ok := pendingLibraryFileAcquisitionFor(book)
	return ok && view.Actionable
}

// note is the margin sentence the failure presents in Reading and Book detail.
func (v epubAcquisitionView) note() string {
	if v.InProgress {
		return v.Label + "."
	}
	return v.Label
}

// epubAcquisitionViewFor maps the classified failure onto the learner reason
// and the one recovery the classification returned.
func epubAcquisitionViewFor(classification domain.BookEvidenceClassification) epubAcquisitionView {
	view := epubAcquisitionView{}
	if classification.Recovery == domain.RecoveryRetryAcquisition {
		view.Recovery = epubAcquisitionRetryLabel
		view.Actionable = true
	}
	switch classification.Acquisition.State {
	case domain.AcquisitionInProgress:
		view.Label = epubAcquisitionInProgressLabel
		view.InProgress = true
	case domain.AcquisitionEntryMissing:
		view.Label = epubAcquisitionEntryMissingLabel
	case domain.AcquisitionFetchFailed:
		view.Label = epubAcquisitionDownloadFailedLabel
	case domain.AcquisitionLibraryFileMissing:
		view.Label = epubAcquisitionFileMissingLabel
	case domain.AcquisitionSourceOversize:
		view.Label = epubAcquisitionOversizeLabel
	case domain.AcquisitionSourceFormatUnknown, domain.AcquisitionSourceRefused:
		view.Label = epubAcquisitionFormatLabel
	case domain.AcquisitionImportFailed:
		view.Label = epubAcquisitionImportFailedLabel
	case domain.AcquisitionNone:
	}
	return view
}
