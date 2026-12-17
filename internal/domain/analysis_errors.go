package domain

import "errors"

// Sentinels the analysis and source structure update submissions return for
// refusals the web app matches without importing analysis. They live in domain
// so handlers and submission adapters share one value.
var (
	// ErrEPUBRequired refuses an analysis submission for a source that is not
	// an EPUB.
	ErrEPUBRequired = errors.New("analysis requires an EPUB source")

	// ErrAnalysisUpdateChanged reports that the published analysis or the current
	// Analysis pipeline identity changed after the learner was offered an Analysis
	// update. Nothing is submitted; the learner reviews the refreshed offer.
	ErrAnalysisUpdateChanged = errors.New("analysis update offer changed")

	// ErrSourceStructureUpdateChanged reports that the checked source structure
	// offer, the expected source evidence, or the running extraction contract
	// changed after the learner was shown it. Nothing is adopted or queued.
	ErrSourceStructureUpdateChanged = errors.New("source structure update offer changed")

	// ErrWithdrawnClassicalDefinition refuses preparation of a Reading unit the
	// running release no longer carries.
	ErrWithdrawnClassicalDefinition = errors.New("analysis: the Reading unit is no longer in the Classical catalog")
)
